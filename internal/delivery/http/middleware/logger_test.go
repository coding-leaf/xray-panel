package middleware

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRecovery_LogsContextAndStackAndReturns500(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var logBuf bytes.Buffer
	origLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(origLogger) })

	r := gin.New()
	r.Use(SlogLogger(), Recovery())
	r.GET("/panic-before-write", func(c *gin.Context) {
		panic("unexpected nil deref")
	})

	req := httptest.NewRequest(http.MethodGet, "/panic-before-write", nil)
	req.Header.Set("X-Request-ID", "req-test-123")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected status 500, got %d (body: %s)", w.Code, w.Body.String())
	}

	var body map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("expected valid JSON error body, got %q: %v", w.Body.String(), err)
	}
	if body["error"] != "internal server error" {
		t.Fatalf("unexpected error message: %q", body["error"])
	}
	if body["code"] != "INTERNAL_ERROR" {
		t.Fatalf("expected code INTERNAL_ERROR, got %q", body["code"])
	}

	logged := logBuf.String()
	for _, want := range []string{
		"HTTP Panic Recovered",
		"request_id=req-test-123",
		"method=GET",
		"path=/panic-before-write",
		"panic=\"unexpected nil deref\"",
		"stack=",
	} {
		if !strings.Contains(logged, want) {
			t.Fatalf("expected recovery log to contain %q, got:\n%s", want, logged)
		}
	}
}

func TestRecovery_DoesNotOverwriteAlreadyWrittenResponse(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var logBuf bytes.Buffer
	origLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(origLogger) })

	nextCalled := false
	r := gin.New()
	r.Use(SlogLogger(), Recovery())
	r.GET("/panic-after-write", func(c *gin.Context) {
		c.String(http.StatusOK, "partial-stream-ok")
		c.Writer.Flush()
		panic("mid-stream boom")
	}, func(c *gin.Context) {
		nextCalled = true
	})

	req := httptest.NewRequest(http.MethodGet, "/panic-after-write", nil)
	req.Header.Set("X-Request-ID", "req-stream-456")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected original 200 status preserved, got %d", w.Code)
	}
	if w.Body.String() != "partial-stream-ok" {
		t.Fatalf("expected original body preserved without appended 500 JSON, got %q", w.Body.String())
	}
	if nextCalled {
		t.Fatal("expected subsequent handler not to be called after panic abort")
	}

	logged := logBuf.String()
	for _, want := range []string{
		"HTTP Panic Recovered",
		"request_id=req-stream-456",
		"method=GET",
		"path=/panic-after-write",
		"mid-stream boom",
		"stack=",
	} {
		if !strings.Contains(logged, want) {
			t.Fatalf("expected recovery log to contain %q, got:\n%s", want, logged)
		}
	}
}
