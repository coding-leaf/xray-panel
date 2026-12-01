package xrayrpc

import (
	"context"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"panel/internal/domain"
	"panel/internal/xrayrpc/proto"

	"google.golang.org/grpc"
)

type mockHandlerServer struct {
	proto.UnimplementedHandlerServiceServer
	calls        atomic.Int64
	mu           sync.Mutex
	inboundUsers map[string][]*proto.User
}

func (m *mockHandlerServer) AlterInbound(ctx context.Context, req *proto.AlterInboundRequest) (*proto.AlterInboundResponse, error) {
	m.calls.Add(1)
	return &proto.AlterInboundResponse{}, nil
}

func (m *mockHandlerServer) GetInboundUsers(ctx context.Context, req *proto.GetInboundUserRequest) (*proto.GetInboundUserResponse, error) {
	m.calls.Add(1)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.inboundUsers == nil {
		return &proto.GetInboundUserResponse{}, nil
	}
	return &proto.GetInboundUserResponse{
		Users: m.inboundUsers[req.GetTag()],
	}, nil
}

type mockStatsServer struct {
	proto.UnimplementedStatsServiceServer
	calls  atomic.Int64
	uptime atomic.Uint32
}

func (m *mockStatsServer) QueryStats(ctx context.Context, req *proto.QueryStatsRequest) (*proto.QueryStatsResponse, error) {
	m.calls.Add(1)
	return &proto.QueryStatsResponse{
		Stat: []*proto.Stat{
			{Name: "user>>>alice@example.com>>>traffic>>>uplink", Value: 1024},
			{Name: "inbound>>>vless-in>>>traffic>>>downlink", Value: 2048},
			{Name: "outbound>>>direct>>>traffic>>>uplink", Value: 512},
			{Name: "user>>>zero@example.com>>>traffic>>>uplink", Value: 0},
		},
	}, nil
}

func (m *mockStatsServer) GetSysStats(ctx context.Context, req *proto.SysStatsRequest) (*proto.SysStatsResponse, error) {
	m.calls.Add(1)
	return &proto.SysStatsResponse{
		NumGoroutine: 42,
		Uptime:       m.uptime.Load(),
	}, nil
}

func startMockGRPCServer(t *testing.T) (string, *mockHandlerServer, *mockStatsServer, func()) {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp failed: %v", err)
	}
	srv := grpc.NewServer()
	hSrv := &mockHandlerServer{}
	sSrv := &mockStatsServer{}
	proto.RegisterHandlerServiceServer(srv, hSrv)
	proto.RegisterStatsServiceServer(srv, sSrv)

	go func() {
		_ = srv.Serve(lis)
	}()

	cleanup := func() {
		srv.Stop()
		_ = lis.Close()
	}
	return lis.Addr().String(), hSrv, sSrv, cleanup
}

func TestGRPCClient_OperationsAndAllProtocols(t *testing.T) {
	addr, hSrv, sSrv, cleanup := startMockGRPCServer(t)
	defer cleanup()

	sSrv.uptime.Store(12345)

	buildUser := func(email string, inbound *domain.Inbound, user *domain.User) *proto.User {
		t.Helper()
		msg, err := BuildAccountMessage(inbound, user)
		if err != nil {
			t.Fatalf("BuildAccountMessage(%s): %v", inbound.Protocol, err)
		}
		return &proto.User{
			Level:   0,
			Email:   email,
			Account: msg,
		}
	}

	hSrv.mu.Lock()
	hSrv.inboundUsers = map[string][]*proto.User{
		"vless-in": {
			buildUser("vless@example.com", &domain.Inbound{
				Tag:            "vless-in",
				Protocol:       "vless",
				StreamSettings: `{"network":"tcp","security":"reality"}`,
			}, &domain.User{
				Email: "vless@example.com",
				UUID:  "11111111-2222-3333-4444-555555555555",
				Flow:  "xtls-rprx-vision",
			}),
		},
		"ss-in": {
			buildUser("ss@example.com", &domain.Inbound{
				Tag:          "ss-in",
				Protocol:     "shadowsocks",
				SettingsJSON: `{"method":"aes-256-gcm"}`,
			}, &domain.User{
				Email: "ss@example.com",
				UUID:  "ss-pass",
			}),
		},
		"ss2022-in": {
			buildUser("ss2022@example.com", &domain.Inbound{
				Tag:          "ss2022-in",
				Protocol:     "shadowsocks-2022",
				SettingsJSON: `{"method":"2022-blake3-aes-128-gcm"}`,
			}, &domain.User{
				Email: "ss2022@example.com",
				UUID:  "ss2022-key==",
			}),
		},
	}
	hSrv.mu.Unlock()

	client := NewGRPCClient(addr)
	defer func() {
		_ = client.Close()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := client.AddUser(ctx, &domain.Inbound{Tag: "vless-in", Protocol: "vless"}, &domain.User{
		Email: "alice@example.com",
		UUID:  "11111111-2222-3333-4444-555555555555",
	}); err != nil {
		t.Fatalf("AddUser failed: %v", err)
	}
	if err := client.RemoveUser(ctx, "vless-in", "alice@example.com"); err != nil {
		t.Fatalf("RemoveUser failed: %v", err)
	}
	stats, err := client.QueryTrafficStats(ctx, true)
	if err != nil {
		t.Fatalf("QueryTrafficStats failed: %v", err)
	}
	if len(stats) != 3 {
		t.Fatalf("expected 3 stats, got %d", len(stats))
	}
	uptime, err := client.GetSysUptime(ctx)
	if err != nil || uptime != 12345 {
		t.Fatalf("GetSysUptime = %d, err=%v, want 12345", uptime, err)
	}
	got, err := client.GetInboundUsers(ctx, "ss2022-in")
	if err != nil || len(got) != 1 || got[0].Protocol != "shadowsocks-2022" {
		t.Fatalf("GetInboundUsers(ss2022-in) = %+v, err=%v", got, err)
	}
}
