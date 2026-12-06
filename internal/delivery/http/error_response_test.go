package http

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"panel/internal/domain"

	"github.com/gin-gonic/gin"
)

func TestWriteDomainError(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantSubstr string
		forbidText string
	}{
		{
			name:       "invalid input",
			err:        fmt.Errorf("%w: bad field", domain.ErrInvalidInput),
			wantStatus: http.StatusBadRequest,
			wantCode:   ErrCodeInvalidInput,
			wantSubstr: "bad field",
		},
		{
			name:       "invalid config",
			err:        fmt.Errorf("%w: bad json", domain.ErrInvalidConfig),
			wantStatus: http.StatusBadRequest,
			wantCode:   ErrCodeInvalidInput,
			wantSubstr: "bad json",
		},
		{
			name:       "unauthorized",
			err:        domain.ErrUnauthorized,
			wantStatus: http.StatusUnauthorized,
			wantCode:   ErrCodeUnauthorized,
		},
		{
			name:       "forbidden",
			err:        domain.ErrForbidden,
			wantStatus: http.StatusForbidden,
			wantCode:   ErrCodeForbidden,
		},
		{
			name:       "user disabled",
			err:        domain.ErrUserDisabled,
			wantStatus: http.StatusForbidden,
			wantCode:   ErrCodeForbidden,
		},
		{
			name:       "not found",
			err:        domain.ErrNotFound,
			wantStatus: http.StatusNotFound,
			wantCode:   ErrCodeNotFound,
		},
		{
			name:       "already exists",
			err:        domain.ErrAlreadyExists,
			wantStatus: http.StatusConflict,
			wantCode:   ErrCodeConflict,
		},
		{
			name:       "node has inbounds",
			err:        domain.ErrNodeHasInbounds,
			wantStatus: http.StatusConflict,
			wantCode:   ErrCodeConflict,
		},
		{
			name:       "backup in progress",
			err:        domain.ErrBackupInProgress,
			wantStatus: http.StatusConflict,
			wantCode:   ErrCodeConflict,
		},
		{
			name:       "rate limited",
			err:        domain.ErrIPRateLimited,
			wantStatus: http.StatusTooManyRequests,
			wantCode:   ErrCodeRateLimited,
		},
		{
			name:       "xray unavailable",
			err:        domain.ErrXrayUnavailable,
			wantStatus: http.StatusServiceUnavailable,
			wantCode:   ErrCodeServiceUnavailable,
		},
		{
			name:       "unknown internal error is sanitized",
			err:        errors.New("secret sqlite internal path /var/lib/secret.db"),
			wantStatus: http.StatusInternalServerError,
			wantCode:   ErrCodeInternal,
			wantSubstr: "operation failed",
			forbidText: "secret sqlite",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/test", nil)

			writeDomainError(c, tc.err, "operation failed")

			if w.Code != tc.wantStatus {
				t.Fatalf("expected status %d, got %d (body: %s)", tc.wantStatus, w.Code, w.Body.String())
			}
			var body map[string]string
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatalf("unmarshal error body failed: %v", err)
			}
			if body["code"] != tc.wantCode {
				t.Fatalf("expected code %q, got %q", tc.wantCode, body["code"])
			}
			if tc.wantSubstr != "" && !strings.Contains(body["error"], tc.wantSubstr) {
				t.Fatalf("expected error to contain %q, got %q", tc.wantSubstr, body["error"])
			}
			if tc.forbidText != "" && strings.Contains(w.Body.String(), tc.forbidText) {
				t.Fatalf("response leaked internal error text %q: %s", tc.forbidText, w.Body.String())
			}
		})
	}
}

func TestParsePositiveUintID(t *testing.T) {
	gin.SetMode(gin.TestMode)

	invalidValues := []string{"", "0", "-1", "-42", "abc", "12abc", "1.5"}
	for _, raw := range invalidValues {
		t.Run("invalid_"+raw, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Params = gin.Params{{Key: "id", Value: raw}}

			id, ok := parsePositiveUintID(c, "id", "user id")
			if ok || id != 0 {
				t.Fatalf("expected invalid for %q, got id=%d ok=%v", raw, id, ok)
			}
			if w.Code != http.StatusBadRequest {
				t.Fatalf("expected 400 for %q, got %d", raw, w.Code)
			}
			var body map[string]string
			_ = json.Unmarshal(w.Body.Bytes(), &body)
			if body["code"] != ErrCodeInvalidInput || body["error"] != "invalid user id" {
				t.Fatalf("unexpected error payload for %q: %+v", raw, body)
			}
		})
	}

	t.Run("valid_positive", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: "id", Value: "42"}}

		id, ok := parsePositiveUintID(c, "id", "user id")
		if !ok || id != 42 {
			t.Fatalf("expected (42, true), got (%d, %v)", id, ok)
		}
	})
}

func TestBindJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)
	type sample struct {
		Name string `json:"name" binding:"required"`
	}

	t.Run("invalid json returns 400 with code", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/test", bytes.NewReader([]byte(`{bad`)))
		c.Request.Header.Set("Content-Type", "application/json")

		_, ok := bindJSON[sample](c)
		if ok {
			t.Fatal("expected bindJSON to return false")
		}
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", w.Code)
		}
		var body map[string]string
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		if body["code"] != ErrCodeInvalidInput {
			t.Fatalf("expected code %q, got %q", ErrCodeInvalidInput, body["code"])
		}
	})

	t.Run("valid json returns parsed struct", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/test", bytes.NewReader([]byte(`{"name":"ok"}`)))
		c.Request.Header.Set("Content-Type", "application/json")

		got, ok := bindJSON[sample](c)
		if !ok || got.Name != "ok" {
			t.Fatalf("expected ({ok}, true), got (%+v, %v)", got, ok)
		}
	})
}
