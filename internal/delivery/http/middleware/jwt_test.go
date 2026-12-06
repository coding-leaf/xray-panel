package middleware_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"panel/internal/delivery/http/middleware"

	"github.com/gin-gonic/gin"
)

func TestJWTAuth_TokenVersionValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	secret := "jwt-middleware-secret"

	newEngine := func(validators ...middleware.TokenVersionValidator) *gin.Engine {
		r := gin.New()
		r.GET("/protected", middleware.JWTAuth(secret, validators...), func(c *gin.Context) {
			username, _ := c.Get("username")
			c.JSON(http.StatusOK, gin.H{"username": username})
		})
		return r
	}

	tokenV0, err := middleware.GenerateToken("admin", secret, time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}
	tokenV2, err := middleware.GenerateTokenWithVersion("admin", 2, secret, time.Hour)
	if err != nil {
		t.Fatalf("GenerateTokenWithVersion failed: %v", err)
	}

	t.Run("No validator preserves backward compatibility", func(t *testing.T) {
		r := newEngine()
		req := httptest.NewRequest(http.MethodGet, "/protected", nil)
		req.Header.Set("Authorization", "Bearer "+tokenV0)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("Nil validator is ignored safely", func(t *testing.T) {
		r := newEngine(nil)
		req := httptest.NewRequest(http.MethodGet, "/protected", nil)
		req.Header.Set("Authorization", "Bearer "+tokenV0)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("Validator rejects revoked version with 401 and accepts current version", func(t *testing.T) {
		var seenVersion int64
		validator := func(ctx context.Context, username string, tokenVersion int64) error {
			seenVersion = tokenVersion
			if username != "admin" || tokenVersion != 2 {
				return errors.New("revoked")
			}
			return nil
		}
		r := newEngine(validator)

		// Old token v0 -> 401
		reqOld := httptest.NewRequest(http.MethodGet, "/protected", nil)
		reqOld.Header.Set("Authorization", "Bearer "+tokenV0)
		wOld := httptest.NewRecorder()
		r.ServeHTTP(wOld, reqOld)
		if wOld.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for revoked token, got %d: %s", wOld.Code, wOld.Body.String())
		}
		var errBody map[string]string
		if err := json.Unmarshal(wOld.Body.Bytes(), &errBody); err != nil {
			t.Fatalf("unmarshal 401 response failed: %v", err)
		}
		if errBody["code"] != "UNAUTHORIZED" {
			t.Fatalf("expected code UNAUTHORIZED, got %q", errBody["code"])
		}
		if seenVersion != 0 {
			t.Fatalf("expected validator to receive version 0, got %d", seenVersion)
		}

		// Current token v2 -> 200
		reqCur := httptest.NewRequest(http.MethodGet, "/protected", nil)
		reqCur.Header.Set("Authorization", "Bearer "+tokenV2)
		wCur := httptest.NewRecorder()
		r.ServeHTTP(wCur, reqCur)
		if wCur.Code != http.StatusOK {
			t.Fatalf("expected 200 for current token, got %d: %s", wCur.Code, wCur.Body.String())
		}
		if seenVersion != 2 {
			t.Fatalf("expected validator to receive version 2, got %d", seenVersion)
		}
	})
}
