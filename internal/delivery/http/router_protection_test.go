package http_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	deliveryHTTP "panel/internal/delivery/http"
	"panel/internal/domain"
	"panel/internal/service"

	"github.com/gin-gonic/gin"
)

type mockSubUserRepo struct{}

func (m *mockSubUserRepo) GetByID(ctx context.Context, id uint) (*domain.User, error) {
	return nil, nil
}
func (m *mockSubUserRepo) GetByUUID(ctx context.Context, uuid string) (*domain.User, error) {
	return nil, nil
}
func (m *mockSubUserRepo) GetByEmail(ctx context.Context, email string) (*domain.User, error) {
	return nil, nil
}
func (m *mockSubUserRepo) GetBySubToken(ctx context.Context, token string) (*domain.User, error) {
	return &domain.User{
		ID:          1,
		Email:       "test@example.com",
		UUID:        "11111111-1111-1111-1111-111111111111",
		SubToken:    "valid-token",
		Enabled:     true,
		InboundTags: "in-1",
	}, nil
}
func (m *mockSubUserRepo) ListByInboundTag(ctx context.Context, tag string) ([]domain.User, error) {
	return nil, nil
}
func (m *mockSubUserRepo) ListAll(ctx context.Context) ([]domain.User, error) { return nil, nil }
func (m *mockSubUserRepo) Create(ctx context.Context, u *domain.User) error   { return nil }
func (m *mockSubUserRepo) Update(ctx context.Context, u *domain.User) error   { return nil }
func (m *mockSubUserRepo) UpdateFields(ctx context.Context, id uint, fields map[string]interface{}) error {
	return nil
}
func (m *mockSubUserRepo) Delete(ctx context.Context, id uint) error { return nil }
func (m *mockSubUserRepo) AddTraffic(ctx context.Context, email string, up, down int64) error {
	return nil
}
func (m *mockSubUserRepo) ResetTraffic(ctx context.Context, id uint) error { return nil }

type mockSubInboundRepo struct{}

func (m *mockSubInboundRepo) ListEnabled(ctx context.Context) ([]domain.Inbound, error) {
	return nil, nil
}
func (m *mockSubInboundRepo) ListAll(ctx context.Context) ([]domain.Inbound, error) { return nil, nil }
func (m *mockSubInboundRepo) FindByNodeID(ctx context.Context, nodeID uint) ([]domain.Inbound, error) {
	return nil, nil
}
func (m *mockSubInboundRepo) GetByID(ctx context.Context, id uint) (*domain.Inbound, error) {
	return nil, nil
}
func (m *mockSubInboundRepo) GetByTag(ctx context.Context, tag string) (*domain.Inbound, error) {
	return nil, nil
}
func (m *mockSubInboundRepo) Create(ctx context.Context, inb *domain.Inbound) error { return nil }
func (m *mockSubInboundRepo) Update(ctx context.Context, inb *domain.Inbound) error { return nil }
func (m *mockSubInboundRepo) Delete(ctx context.Context, id uint) error             { return nil }
func (m *mockSubInboundRepo) AddTraffic(ctx context.Context, tag string, up, down int64) error {
	return nil
}

type mockSubSettingRepo struct{}

func (m *mockSubSettingRepo) Get(ctx context.Context, key string) (string, error) {
	return "", domain.ErrNotFound
}
func (m *mockSubSettingRepo) Set(ctx context.Context, key, val string) error { return nil }
func (m *mockSubSettingRepo) GetAll(ctx context.Context) (map[string]string, error) {
	return make(map[string]string), nil
}

type mockAuthAdminRepo struct{}

func (m *mockAuthAdminRepo) GetByUsername(ctx context.Context, username string) (*domain.AdminUser, error) {
	return nil, domain.ErrNotFound
}
func (m *mockAuthAdminRepo) Update(ctx context.Context, admin *domain.AdminUser) error { return nil }
func (m *mockAuthAdminRepo) Create(ctx context.Context, admin *domain.AdminUser) error { return nil }

func TestRouter_SubRateLimiterAndBodySizeLimit(t *testing.T) {
	userRepo := &mockSubUserRepo{}
	inboundRepo := &mockSubInboundRepo{}
	settingRepo := &mockSubSettingRepo{}
	subSvc := service.NewSubService(userRepo, inboundRepo, settingRepo)
	subHandler := deliveryHTTP.NewSubHandler(subSvc)
	authSvc := service.NewAuthService(&mockAuthAdminRepo{}, "test-secret")
	authHandler := deliveryHTTP.NewAuthHandler(authSvc)

	handlers := &deliveryHTTP.Handlers{
		Auth: authHandler,
		Sub:  subHandler,
	}

	router := deliveryHTTP.SetupRouter(handlers, "test-secret", nil)

	t.Run("Sub endpoint rate limiter triggers on excessive requests", func(t *testing.T) {
		// Send 61 requests to /sub/valid-token
		hit429 := false
		for i := 0; i < 65; i++ {
			req, _ := http.NewRequest("GET", "/sub/valid-token", nil)
			req.RemoteAddr = "192.0.2.1:12345"
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code == http.StatusTooManyRequests {
				hit429 = true
				break
			}
		}
		if !hit429 {
			t.Fatalf("expected rate limiter to trigger 429 Too Many Requests within 65 requests")
		}
	})

	t.Run("Request body exceeding 10MB is rejected", func(t *testing.T) {
		// Create an oversized body (> 10MB)
		oversized := make([]byte, 11*1024*1024)
		req, _ := http.NewRequest("POST", "/api/auth/login", bytes.NewReader(oversized))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "192.0.2.2:12345"
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		// Handler or Gin ShouldBindJSON will fail reading the body
		if w.Code != http.StatusBadRequest {
			t.Fatalf("oversized body responded with status %d (expected 400 Bad Request on read error)", w.Code)
		}
	})
}

func TestRouter_CORS_StrictSameOriginAndAllowlist(t *testing.T) {
	subSvc := service.NewSubService(&mockSubUserRepo{}, &mockSubInboundRepo{}, &mockSubSettingRepo{})
	subHandler := deliveryHTTP.NewSubHandler(subSvc)

	t.Run("default strict same-origin omits ACAO and rejects cross-origin preflight", func(t *testing.T) {
		router := deliveryHTTP.SetupRouter(&deliveryHTTP.Handlers{
			Sub: subHandler,
		}, "test-secret", nil)

		// Cross-origin GET must not emit Access-Control-Allow-Origin.
		req := httptest.NewRequest(http.MethodGet, "/sub/valid-token", nil)
		req.Header.Set("Origin", "https://evil.example.com")
		req.RemoteAddr = "198.51.100.10:1234"
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("expected no Access-Control-Allow-Origin by default, got %q", got)
		}

		// Cross-origin OPTIONS preflight must be rejected with 403 and no ACAO.
		optReq := httptest.NewRequest(http.MethodOptions, "/api/auth/login", nil)
		optReq.Header.Set("Origin", "https://evil.example.com")
		optReq.RemoteAddr = "198.51.100.10:1235"
		optW := httptest.NewRecorder()
		router.ServeHTTP(optW, optReq)
		if optW.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden on disallowed OPTIONS preflight, got %d", optW.Code)
		}
		if got := optW.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("expected no Access-Control-Allow-Origin on disallowed preflight, got %q", got)
		}
	})

	t.Run("configured allowlist echoes exact origin with Vary and ignores wildcard", func(t *testing.T) {
		router := deliveryHTTP.SetupRouter(&deliveryHTTP.Handlers{
			Sub: subHandler,
			CORSOrigins: []string{
				" https://panel.example.com/ ",
				"*",
				"",
				"https://admin.example.com:8443",
			},
		}, "test-secret", nil)

		// Allowlisted GET
		req := httptest.NewRequest(http.MethodGet, "/sub/valid-token", nil)
		req.Header.Set("Origin", "https://panel.example.com")
		req.RemoteAddr = "198.51.100.20:1234"
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != "https://panel.example.com" {
			t.Fatalf("expected ACAO https://panel.example.com, got %q", got)
		}
		if vary := w.Header().Values("Vary"); !strings.Contains(strings.Join(vary, ","), "Origin") {
			t.Fatalf("expected Vary: Origin header, got %v", vary)
		}

		// Allowlisted OPTIONS preflight
		optReq := httptest.NewRequest(http.MethodOptions, "/api/auth/login", nil)
		optReq.Header.Set("Origin", "https://admin.example.com:8443")
		optW := httptest.NewRecorder()
		router.ServeHTTP(optW, optReq)
		if optW.Code != http.StatusNoContent {
			t.Fatalf("expected 204 No Content on allowlisted preflight, got %d", optW.Code)
		}
		if got := optW.Header().Get("Access-Control-Allow-Origin"); got != "https://admin.example.com:8443" {
			t.Fatalf("expected ACAO https://admin.example.com:8443, got %q", got)
		}
		if vary := optW.Header().Values("Vary"); !strings.Contains(strings.Join(vary, ","), "Origin") {
			t.Fatalf("expected Vary: Origin header on preflight, got %v", vary)
		}

		// Disallowed origin GET: Vary present, no ACAO
		badReq := httptest.NewRequest(http.MethodGet, "/sub/valid-token", nil)
		badReq.Header.Set("Origin", "https://evil.example.com")
		badReq.RemoteAddr = "198.51.100.21:1234"
		badW := httptest.NewRecorder()
		router.ServeHTTP(badW, badReq)
		if got := badW.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("expected no ACAO for disallowed origin, got %q", got)
		}
		if vary := badW.Header().Values("Vary"); !strings.Contains(strings.Join(vary, ","), "Origin") {
			t.Fatalf("expected Vary: Origin header when allowlist is active, got %v", vary)
		}

		// Disallowed origin OPTIONS: 403, no ACAO
		badOpt := httptest.NewRequest(http.MethodOptions, "/api/auth/login", nil)
		badOpt.Header.Set("Origin", "https://evil.example.com")
		badOptW := httptest.NewRecorder()
		router.ServeHTTP(badOptW, badOpt)
		if badOptW.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden for disallowed OPTIONS, got %d", badOptW.Code)
		}
		if got := badOptW.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("expected no ACAO for disallowed OPTIONS, got %q", got)
		}

		// Wildcard "*" in allowlist must be ignored even if Origin: * is sent
		starOpt := httptest.NewRequest(http.MethodOptions, "/api/auth/login", nil)
		starOpt.Header.Set("Origin", "*")
		starOptW := httptest.NewRecorder()
		router.ServeHTTP(starOptW, starOpt)
		if starOptW.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden for Origin: *, got %d", starOptW.Code)
		}
		if got := starOptW.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("expected no ACAO for Origin: *, got %q", got)
		}
	})
}

func TestRouter_AgentEndpoints_RateLimitBeforeAuth(t *testing.T) {
	subSvc := service.NewSubService(&mockSubUserRepo{}, &mockSubInboundRepo{}, &mockSubSettingRepo{})
	var authCalls atomic.Int64

	router := deliveryHTTP.SetupRouter(&deliveryHTTP.Handlers{
		Sub:   deliveryHTTP.NewSubHandler(subSvc),
		Agent: deliveryHTTP.NewAgentHandler(nil),
		AgentAuth: func(c *gin.Context) {
			authCalls.Add(1)
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid agent token"})
		},
	}, "test-secret", nil)

	hit429 := false
	for i := 0; i < 125; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/agent/sync", strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer forged-token")
		req.RemoteAddr = "198.51.100.99:50000"
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code == http.StatusTooManyRequests {
			hit429 = true
			break
		}
	}
	if !hit429 {
		t.Fatalf("expected /api/agent/sync to trigger 429 Too Many Requests beyond 120-M")
	}

	callsAtBlock := authCalls.Load()
	if callsAtBlock > 121 {
		t.Fatalf("expected rate limiter to execute before AgentAuth (~120 calls), got %d calls", callsAtBlock)
	}

	// Extra request from same IP to /api/agent/commands/:id/result must also be rate-limited before AgentAuth.
	cmdReq := httptest.NewRequest(http.MethodPost, "/api/agent/commands/cmd-1/result", strings.NewReader(`{}`))
	cmdReq.Header.Set("Authorization", "Bearer forged-token")
	cmdReq.RemoteAddr = "198.51.100.99:50001"
	cmdW := httptest.NewRecorder()
	router.ServeHTTP(cmdW, cmdReq)
	if cmdW.Code != http.StatusTooManyRequests {
		t.Fatalf("expected /api/agent/commands/:id/result to share agent IP rate limiter (429), got %d", cmdW.Code)
	}
	if authCalls.Load() != callsAtBlock {
		t.Fatalf("expected AgentAuth not to be invoked when rate-limited, calls changed from %d to %d", callsAtBlock, authCalls.Load())
	}

	// Different IP is unaffected.
	otherReq := httptest.NewRequest(http.MethodPost, "/api/agent/sync", strings.NewReader(`{}`))
	otherReq.Header.Set("Authorization", "Bearer forged-token")
	otherReq.RemoteAddr = "198.51.100.100:50000"
	otherW := httptest.NewRecorder()
	router.ServeHTTP(otherW, otherReq)
	if otherW.Code != http.StatusUnauthorized {
		t.Fatalf("expected different IP to reach AgentAuth (401), got %d", otherW.Code)
	}
}

func TestRouter_SecurityResponseHeaders(t *testing.T) {
	subSvc := service.NewSubService(&mockSubUserRepo{}, &mockSubInboundRepo{}, &mockSubSettingRepo{})
	router := deliveryHTTP.SetupRouter(&deliveryHTTP.Handlers{
		Sub: deliveryHTTP.NewSubHandler(subSvc),
	}, "test-secret", nil)

	req := httptest.NewRequest(http.MethodGet, "/sub/valid-token", nil)
	req.RemoteAddr = "198.51.100.77:1234"
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if got := w.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("expected X-Frame-Options DENY, got %q", got)
	}
	if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("expected X-Content-Type-Options nosniff, got %q", got)
	}
	if got := w.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Fatalf("expected Referrer-Policy no-referrer, got %q", got)
	}
	wantCSP := "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; object-src 'none'; base-uri 'self'"
	if got := w.Header().Get("Content-Security-Policy"); got != wantCSP {
		t.Fatalf("expected CSP %q, got %q", wantCSP, got)
	}
}

