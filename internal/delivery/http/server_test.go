package http_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	deliveryHTTP "panel/internal/delivery/http"
)

func getFreePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen on random port: %v", err)
	}
	defer l.Close()
	_, port, err := net.SplitHostPort(l.Addr().String())
	if err != nil {
		t.Fatalf("failed to split host port: %v", err)
	}
	return port
}

func TestServer_GracefulShutdown(t *testing.T) {
	port := getFreePort(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/ping", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("pong"))
	})

	srv := deliveryHTTP.NewServer("127.0.0.1", port, mux, deliveryHTTP.WithShutdownTimeout(2*time.Second))

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)

	go func() {
		errCh <- srv.Start(ctx)
	}()

	// Wait for server to be reachable
	client := &http.Client{Timeout: 500 * time.Millisecond}
	var resp *http.Response
	for i := 0; i < 20; i++ {
		time.Sleep(50 * time.Millisecond)
		var err error
		resp, err = client.Get("http://127.0.0.1:" + port + "/ping")
		if err == nil {
			break
		}
	}
	if resp == nil {
		cancel()
		t.Fatal("failed to reach HTTP server")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "pong" {
		t.Fatalf("expected pong, got %s", string(body))
	}

	// Trigger graceful shutdown
	cancel()

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("expected nil error on graceful shutdown, got: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server failed to shutdown within timeout")
	}
}

func TestServer_BindError(t *testing.T) {
	// Bind a port on 127.0.0.1 first
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen: %v", err)
	}
	defer l.Close()

	_, port, _ := net.SplitHostPort(l.Addr().String())

	mux := http.NewServeMux()
	srv := deliveryHTTP.NewServer("127.0.0.1", port, mux)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err = srv.Start(ctx)
	if err == nil {
		t.Fatal("expected bind error when port is already in use, got nil")
	}
}

func TestServer_NilServer(t *testing.T) {
	srv := deliveryHTTP.NewServerWithHTTPServer(nil)
	err := srv.Start(context.Background())
	if err == nil {
		t.Fatal("expected error with nil http.Server")
	}
}

func TestServer_KeepAliveDraining(t *testing.T) {
	port := getFreePort(t)
	mux := http.NewServeMux()

	requestStarted := make(chan struct{}, 1)
	requestFinished := make(chan struct{}, 1)

	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		select {
		case requestStarted <- struct{}{}:
		default:
		}
		// Simulate in-flight slow processing
		time.Sleep(150 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("slow-completed"))
		select {
		case requestFinished <- struct{}{}:
		default:
		}
	})

	srv := deliveryHTTP.NewServer("127.0.0.1", port, mux, deliveryHTTP.WithShutdownTimeout(2*time.Second))

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)

	go func() {
		errCh <- srv.Start(ctx)
	}()

	// Wait for server to start
	client := &http.Client{Timeout: 3 * time.Second}
	time.Sleep(50 * time.Millisecond)

	// Launch active long-lived request
	respCh := make(chan string, 1)
	go func() {
		resp, err := client.Get("http://127.0.0.1:" + port + "/slow")
		if err != nil {
			respCh <- "err: " + err.Error()
			return
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		respCh <- string(body)
	}()

	// Wait until handler is actively running
	select {
	case <-requestStarted:
	case <-time.After(1 * time.Second):
		cancel()
		t.Fatal("in-flight request did not hit server in time")
	}

	// Trigger shutdown WHILE request is in flight
	cancel()

	// Verify the in-flight request was drained cleanly without being abruptly killed
	select {
	case body := <-respCh:
		if body != "slow-completed" {
			t.Fatalf("expected in-flight request to drain successfully, got: %s", body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight request was not drained in time")
	}

	// Verify server exited cleanly
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("expected nil error on clean drain shutdown, got: %v", err)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("server failed to shutdown cleanly after draining")
	}
}

func TestServer_UnexpectedStop(t *testing.T) {
	port := getFreePort(t)
	mux := http.NewServeMux()
	rawServer := &http.Server{
		Addr:    ":" + port,
		Handler: mux,
	}

	srv := deliveryHTTP.NewServerWithHTTPServer(rawServer)

	ctx := context.Background() // not canceled
	errCh := make(chan error, 1)

	go func() {
		errCh <- srv.Start(ctx)
	}()

	time.Sleep(50 * time.Millisecond)

	// Force premature close without canceling ctx
	_ = rawServer.Close()

	select {
	case err := <-errCh:
		if err == nil {
			t.Fatal("expected non-nil error when server terminates unexpectedly before ctx is canceled")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server did not return after Close()")
	}
}

func TestServer_DefaultTimeoutsAndOverrides(t *testing.T) {
	mux := http.NewServeMux()
	srv := deliveryHTTP.NewServer("127.0.0.1", "8080", mux)
	hs := srv.HTTPServer()
	if hs == nil {
		t.Fatal("expected underlying *http.Server to be initialized")
	}

	if hs.ReadHeaderTimeout != 10*time.Second {
		t.Errorf("expected default ReadHeaderTimeout 10s, got %v", hs.ReadHeaderTimeout)
	}
	if hs.ReadTimeout != 30*time.Second {
		t.Errorf("expected default ReadTimeout 30s, got %v", hs.ReadTimeout)
	}
	if hs.WriteTimeout != 60*time.Second {
		t.Errorf("expected default WriteTimeout 60s, got %v", hs.WriteTimeout)
	}
	if hs.IdleTimeout != 120*time.Second {
		t.Errorf("expected default IdleTimeout 120s, got %v", hs.IdleTimeout)
	}
	if hs.MaxHeaderBytes != 1<<20 {
		t.Errorf("expected default MaxHeaderBytes %d, got %d", 1<<20, hs.MaxHeaderBytes)
	}

	// Verify ServerOption can still override defaults
	customOpt := func(s *deliveryHTTP.Server) {
		raw := s.HTTPServer()
		raw.ReadHeaderTimeout = 3 * time.Second
		raw.ReadTimeout = 15 * time.Second
		raw.WriteTimeout = 45 * time.Second
		raw.IdleTimeout = 90 * time.Second
		raw.MaxHeaderBytes = 512 << 10
	}
	overridden := deliveryHTTP.NewServer("127.0.0.1", "8080", mux, customOpt)
	ohs := overridden.HTTPServer()
	if ohs.ReadHeaderTimeout != 3*time.Second ||
		ohs.ReadTimeout != 15*time.Second ||
		ohs.WriteTimeout != 45*time.Second ||
		ohs.IdleTimeout != 90*time.Second ||
		ohs.MaxHeaderBytes != 512<<10 {
		t.Errorf("expected ServerOption overrides to apply, got %+v", ohs)
	}
}

func TestServer_HostAddrFormatting(t *testing.T) {
	mux := http.NewServeMux()
	cases := []struct {
		name string
		host string
		port string
		want string
	}{
		{name: "loopback ipv4", host: "127.0.0.1", port: "9000", want: "127.0.0.1:9000"},
		{name: "all ipv4", host: "0.0.0.0", port: "9000", want: "0.0.0.0:9000"},
		{name: "loopback ipv6", host: "::1", port: "9000", want: "[::1]:9000"},
		{name: "bracketed ipv6", host: "[::1]", port: "9000", want: "[::1]:9000"},
		{name: "all ipv6", host: "::", port: "9000", want: "[::]:9000"},
		{name: "hostname localhost", host: "localhost", port: "9000", want: "localhost:9000"},
		{name: "empty host wildcard", host: "", port: "9000", want: ":9000"},
		{name: "whitespace padded", host: "  [::1]  ", port: " 9000 ", want: "[::1]:9000"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := deliveryHTTP.NewServer(tc.host, tc.port, mux)
			if got := srv.Addr(); got != tc.want {
				t.Fatalf("NewServer(%q, %q).Addr() = %q, want %q", tc.host, tc.port, got, tc.want)
			}
		})
	}
}

func TestServer_InvalidHostBindError(t *testing.T) {
	mux := http.NewServeMux()
	srv := deliveryHTTP.NewServer("256.256.256.256", "9000", mux)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := srv.Start(ctx); err == nil {
		t.Fatal("expected bind error for invalid listen host, got nil")
	}
}
