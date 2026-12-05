package middleware

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestGzipAPI_CompressesLargeJSONAndSkipsSmallOrBinary(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(GzipAPI())

	largePayload := strings.Repeat(`{"email":"alice@example.com","upBytes":123456,"downBytes":654321},`, 30)
	r.GET("/api/large", func(c *gin.Context) {
		c.Data(http.StatusOK, "application/json; charset=utf-8", []byte("["+largePayload+"]"))
	})
	r.GET("/api/small", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	r.GET("/api/download", func(c *gin.Context) {
		c.Header("Content-Disposition", `attachment; filename="backup.db"`)
		c.Data(http.StatusOK, "application/octet-stream", bytes.Repeat([]byte("BIN"), 400))
	})

	t.Run("compresses JSON response >= 512B when Accept-Encoding includes gzip", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/large", nil)
		req.Header.Set("Accept-Encoding", "br, gzip, deflate")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
		if got := w.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("expected Content-Encoding=gzip, got %q", got)
		}
		if vary := strings.Join(w.Header().Values("Vary"), ","); !strings.Contains(vary, "Accept-Encoding") {
			t.Fatalf("expected Vary Accept-Encoding, got %q", vary)
		}
		if w.Body.Len() >= len(largePayload) {
			t.Fatalf("expected compressed size < raw size, got %d vs %d", w.Body.Len(), len(largePayload))
		}
		zr, err := gzip.NewReader(bytes.NewReader(w.Body.Bytes()))
		if err != nil {
			t.Fatalf("gzip reader failed: %v", err)
		}
		defer zr.Close()
		plain, err := io.ReadAll(zr)
		if err != nil {
			t.Fatalf("gunzip failed: %v", err)
		}
		if string(plain) != "["+largePayload+"]" {
			t.Fatalf("gunzipped body mismatch")
		}
	})

	t.Run("skips gzip when client rejects gzip with q=0", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/large", nil)
		req.Header.Set("Accept-Encoding", "gzip;q=0")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if got := w.Header().Get("Content-Encoding"); got != "" {
			t.Fatalf("expected empty Content-Encoding, got %q", got)
		}
		if w.Body.String() != "["+largePayload+"]" {
			t.Fatalf("expected raw JSON payload")
		}
	})

	t.Run("skips gzip for tiny JSON responses < 512B", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/small", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
		if got := w.Header().Get("Content-Encoding"); got != "" {
			t.Fatalf("expected tiny response to skip gzip, got %q", got)
		}
		if !strings.Contains(w.Body.String(), `"ok":true`) {
			t.Fatalf("unexpected tiny body: %s", w.Body.String())
		}
	})

	t.Run("skips gzip for binary attachment downloads", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/download", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
		if got := w.Header().Get("Content-Encoding"); got != "" {
			t.Fatalf("expected binary download to skip gzip, got %q", got)
		}
		if w.Body.Len() != 1200 {
			t.Fatalf("expected 1200 raw bytes, got %d", w.Body.Len())
		}
	})
}
