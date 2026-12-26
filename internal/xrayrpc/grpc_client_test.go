package xrayrpc

import (
	"context"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"panel/internal/domain"
	"panel/internal/xrayrpc/proto"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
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
	proto.UnimplementedStatsOnlineServiceServer
	calls     atomic.Int64
	uptime    atomic.Uint32
	mu        sync.Mutex
	onlineIPs map[string]map[string]int64
}

func (m *mockStatsServer) GetStatsOnlineIpList(ctx context.Context, req *proto.GetStatsRequest) (*proto.GetStatsOnlineIpListResponse, error) {
	m.calls.Add(1)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.onlineIPs != nil {
		if ips, ok := m.onlineIPs[req.GetName()]; ok {
			return &proto.GetStatsOnlineIpListResponse{
				Name: req.GetName(),
				Ips:  ips,
			}, nil
		}
	}
	return nil, status.Errorf(codes.NotFound, "stat %s not found", req.GetName())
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
	proto.RegisterFullStatsServiceServer(srv, sSrv)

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

func TestGRPCClient_GetAndQueryUsersOnlineIPs(t *testing.T) {
	addr, _, sSrv, cleanup := startMockGRPCServer(t)
	defer cleanup()

	sSrv.mu.Lock()
	sSrv.onlineIPs = map[string]map[string]int64{
		"user>>>alice@example.com>>>online": {
			"203.0.113.2": 100,
			"203.0.113.1": 200,
		},
		"user>>>bob@example.com>>>online": {
			"198.51.100.5": 300,
		},
		"user>>>relay-auto:out1@internal>>>online": {
			"192.0.2.9": 400,
		},
	}
	sSrv.mu.Unlock()

	client := NewGRPCClient(addr)
	defer func() { _ = client.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Single user returns sorted IPs
	aliceIPs, err := client.GetUserOnlineIPs(ctx, "alice@example.com")
	if err != nil {
		t.Fatalf("GetUserOnlineIPs(alice) failed: %v", err)
	}
	if len(aliceIPs) != 2 || aliceIPs[0] != "203.0.113.1" || aliceIPs[1] != "203.0.113.2" {
		t.Fatalf("unexpected alice IPs: %v", aliceIPs)
	}

	// Missing user ("not found") returns (nil, nil)
	missingIPs, err := client.GetUserOnlineIPs(ctx, "offline@example.com")
	if err != nil || len(missingIPs) != 0 {
		t.Fatalf("expected (nil, nil) for offline user, got ips=%v err=%v", missingIPs, err)
	}

	// Internal relay-auto:* account is skipped without querying
	relayIPs, err := client.GetUserOnlineIPs(ctx, "relay-auto:out1@internal")
	if err != nil || len(relayIPs) != 0 {
		t.Fatalf("expected relay-auto account skipped, got ips=%v err=%v", relayIPs, err)
	}

	// Batch query deduplicates, skips relay-auto, and tolerates offline users
	batch, err := client.QueryUsersOnlineIPs(ctx, []string{
		"alice@example.com",
		"alice@example.com",
		"bob@example.com",
		"offline@example.com",
		"relay-auto:out1@internal",
	})
	if err != nil {
		t.Fatalf("QueryUsersOnlineIPs failed: %v", err)
	}
	if len(batch) != 2 || len(batch["alice@example.com"]) != 2 || len(batch["bob@example.com"]) != 1 {
		t.Fatalf("unexpected batch online IPs: %+v", batch)
	}
}

func TestIsOnlineStatNotFoundError_ToleratesUnimplemented(t *testing.T) {
	if !isOnlineStatNotFoundError(status.Error(codes.Unimplemented, "unknown method GetStatsOnlineIpList")) {
		t.Fatal("expected gRPC Unimplemented to be treated as graceful empty online stat")
	}
	if !isOnlineStatNotFoundError(status.Error(codes.NotFound, "stat not found")) {
		t.Fatal("expected gRPC NotFound to be treated as graceful empty online stat")
	}
	if isOnlineStatNotFoundError(status.Error(codes.Unavailable, "connection refused")) {
		t.Fatal("expected gRPC Unavailable to remain an error")
	}
}

func TestTrojanAdapter_CompileClients_RejectsMalformedSettingsJSON(t *testing.T) {
	adapter := &TrojanAdapter{}

	_, err := adapter.CompileClients(&domain.Inbound{
		Tag:          "trojan-bad",
		Protocol:     "trojan",
		SettingsJSON: `{malformed`,
	}, nil, nil)
	if !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for malformed trojan settings json, got %v", err)
	}

	for _, validEmpty := range []string{"", "   ", "null", "{}"} {
		if _, err := adapter.CompileClients(&domain.Inbound{
			Tag:          "trojan-empty",
			Protocol:     "trojan",
			SettingsJSON: validEmpty,
		}, nil, nil); err != nil {
			t.Fatalf("expected %q to succeed, got %v", validEmpty, err)
		}
	}
}

func TestValidateShadowsocksSettingsMethod_And_BuildAccountRejection(t *testing.T) {
	user := &domain.User{Email: "u@example.test", UUID: "secret-key"}
	ssAdapter := &ShadowsocksAdapter{}
	ss2022Adapter := &Shadowsocks2022Adapter{}

	badSettings := []string{
		`{"method":"none"}`,
		`{"method":"plain"}`,
		`{"Method":"NONE"}`,
		`{"cipher":"Plain"}`,
		`{"method":"aes-128-gcm","Method":"none"}`,
		`{"method":"none","method":"aes-128-gcm"}`,
		`{"method":"2022-blake3-aes-128-gcm","Method":"plain"}`,
	}
	for _, s := range badSettings {
		if err := ValidateShadowsocksSettingsMethod(s); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("ValidateShadowsocksSettingsMethod(%s): want ErrInvalidInput, got %v", s, err)
		}
		inb := &domain.Inbound{Tag: "ss-bad", Protocol: "shadowsocks", SettingsJSON: s}
		acc := NewStreamAccessorFromInbound(inb)
		if _, err := ssAdapter.BuildAccount(inb, user, acc); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("ShadowsocksAdapter.BuildAccount(%s): want ErrInvalidInput, got %v", s, err)
		}
		inb2022 := &domain.Inbound{Tag: "ss2022-bad", Protocol: "shadowsocks-2022", SettingsJSON: s}
		if _, err := ss2022Adapter.BuildAccount(inb2022, user, NewStreamAccessorFromInbound(inb2022)); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("Shadowsocks2022Adapter.BuildAccount(%s): want ErrInvalidInput, got %v", s, err)
		}
	}

	for _, good := range []string{`{}`, `{"method":"aes-128-gcm"}`, `{"method":"2022-blake3-aes-256-gcm"}`, `{"cipher":"chacha20-poly1305"}`} {
		if err := ValidateShadowsocksSettingsMethod(good); err != nil {
			t.Fatalf("ValidateShadowsocksSettingsMethod(%s): unexpected error %v", good, err)
		}
	}
}

func TestDecodeAccountMessage_RejectsRemovedAndUnknownShadowsocksCipher(t *testing.T) {
	for _, ct := range []proto.CipherType{proto.CipherType_NONE, proto.CipherType_UNKNOWN, proto.CipherType(99)} {
		msg, err := proto.ToTypedMessage(&proto.ShadowsocksAccount{
			Password:   "pw",
			CipherType: ct,
		})
		if err != nil {
			t.Fatalf("ToTypedMessage(%v) failed: %v", ct, err)
		}
		if got, err := DecodeAccountMessage(msg); err == nil {
			t.Fatalf("DecodeAccountMessage(%v): expected error, got %+v", ct, got)
		}
	}
	if method := cipherTypeToMethod(proto.CipherType_NONE); method != "" {
		t.Fatalf("cipherTypeToMethod(CipherType_NONE) = %q, want empty", method)
	}
}
