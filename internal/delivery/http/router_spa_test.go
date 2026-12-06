package http_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	deliveryHTTP "panel/internal/delivery/http"
	"panel/internal/service"
)

func TestRouter_StaticFilesAndSPAFallback(t *testing.T) {
	staticFS := os.DirFS("../../../web/dist")
	handlers := &deliveryHTTP.Handlers{
		Sub:  deliveryHTTP.NewSubHandler(nil),
		Auth: deliveryHTTP.NewAuthHandler(service.NewAuthService(nil, "secret")),
	}

	router := deliveryHTTP.SetupRouter(handlers, "secret", staticFS)

	t.Run("Serves favicon.svg directly", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/favicon.svg", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 OK for /favicon.svg, got %d", w.Code)
		}
		body := w.Body.String()
		if !strings.Contains(body, "<svg") {
			t.Fatalf("expected svg content, got %s", body)
		}
	})

	t.Run("Serves index.html on SPA routes", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/topology", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 OK for SPA route /topology, got %d", w.Code)
		}
		body := w.Body.String()
		if !strings.Contains(body, "<!DOCTYPE html>") && !strings.Contains(body, "<div id=\"app\">") {
			t.Fatalf("expected index.html content, got %s", body)
		}
	})

	t.Run("API unknown route returns 404 JSON", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/unknown-endpoint", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for unknown api endpoint, got %d", w.Code)
		}
		var errResp map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &errResp); err != nil || errResp["code"] != deliveryHTTP.ErrCodeNotFound {
			t.Fatalf("expected code NOT_FOUND, got body=%s", w.Body.String())
		}
	})
}

func mustGzipBytes(t *testing.T, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		t.Fatalf("gzip write failed: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("gzip close failed: %v", err)
	}
	return buf.Bytes()
}

func mustGunzipBytes(t *testing.T, compressed []byte) string {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		t.Fatalf("gzip NewReader failed: %v", err)
	}
	defer zr.Close()
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("gzip ReadAll failed: %v", err)
	}
	return string(out)
}

func assertSecurityHeadersPresent(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if got := w.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("expected X-Frame-Options DENY, got %q", got)
	}
	if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("expected X-Content-Type-Options nosniff, got %q", got)
	}
	if got := w.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Fatalf("expected Referrer-Policy no-referrer, got %q", got)
	}
	if got := w.Header().Get("Content-Security-Policy"); got == "" {
		t.Fatalf("expected non-empty Content-Security-Policy header")
	}
}

func TestRouter_StaticGzipPrecompressed(t *testing.T) {
	rawHTML := `<!DOCTYPE html><html><body><div id="app">gzipped-spa</div></body></html>`
	rawJS := `console.log("hello gzip");`
	rawCSS := `body{color:#fff}`
	rawSVG := `<svg xmlns="http://www.w3.org/2000/svg"><rect width="1" height="1"/></svg>`

	staticFS := fstest.MapFS{
		"index.html.gz":           {Data: mustGzipBytes(t, []byte(rawHTML))},
		"assets/app-123456.js.gz": {Data: mustGzipBytes(t, []byte(rawJS))},
		"assets/style-abc.css.gz": {Data: mustGzipBytes(t, []byte(rawCSS))},
		"favicon.svg":             {Data: []byte(rawSVG)},
	}

	handlers := &deliveryHTTP.Handlers{
		Sub:  deliveryHTTP.NewSubHandler(nil),
		Auth: deliveryHTTP.NewAuthHandler(service.NewAuthService(nil, "secret")),
	}
	router := deliveryHTTP.SetupRouter(handlers, "secret", staticFS)

	t.Run("serves precompressed js with Accept-Encoding gzip", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/assets/app-123456.js", nil)
		req.Header.Set("Accept-Encoding", "deflate, gzip, br")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", w.Code)
		}
		if got := w.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("expected Content-Encoding=gzip, got %q", got)
		}
		if vary := strings.Join(w.Header().Values("Vary"), ","); !strings.Contains(vary, "Accept-Encoding") {
			t.Fatalf("expected Vary to include Accept-Encoding, got %q", vary)
		}
		if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "application/javascript") {
			t.Fatalf("expected javascript Content-Type, got %q", ct)
		}
		if cc := w.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
			t.Fatalf("expected immutable Cache-Control, got %q", cc)
		}
		assertSecurityHeadersPresent(t, w)
		if got := mustGunzipBytes(t, w.Body.Bytes()); got != rawJS {
			t.Fatalf("gunzipped body mismatch: got %q, want %q", got, rawJS)
		}
	})

	t.Run("serves precompressed css with Accept-Encoding gzip", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/assets/style-abc.css", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", w.Code)
		}
		if got := w.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("expected Content-Encoding=gzip, got %q", got)
		}
		if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "text/css") {
			t.Fatalf("expected text/css Content-Type, got %q", ct)
		}
		if got := mustGunzipBytes(t, w.Body.Bytes()); got != rawCSS {
			t.Fatalf("gunzipped body mismatch: got %q, want %q", got, rawCSS)
		}
	})

	t.Run("decompresses transparently when client omits gzip or sets q=0", func(t *testing.T) {
		for _, acceptEnc := range []string{"", "identity", "gzip;q=0"} {
			req := httptest.NewRequest(http.MethodGet, "/assets/app-123456.js", nil)
			if acceptEnc != "" {
				req.Header.Set("Accept-Encoding", acceptEnc)
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)

			if w.Code != http.StatusOK {
				t.Fatalf("acceptEnc=%q: expected 200 OK, got %d", acceptEnc, w.Code)
			}
			if got := w.Header().Get("Content-Encoding"); got != "" {
				t.Fatalf("acceptEnc=%q: expected empty Content-Encoding, got %q", acceptEnc, got)
			}
			if vary := strings.Join(w.Header().Values("Vary"), ","); !strings.Contains(vary, "Accept-Encoding") {
				t.Fatalf("acceptEnc=%q: expected Vary Accept-Encoding, got %q", acceptEnc, vary)
			}
			if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "application/javascript") {
				t.Fatalf("acceptEnc=%q: expected javascript Content-Type, got %q", acceptEnc, ct)
			}
			assertSecurityHeadersPresent(t, w)
			if w.Body.String() != rawJS {
				t.Fatalf("acceptEnc=%q: body mismatch: got %q, want %q", acceptEnc, w.Body.String(), rawJS)
			}
		}
	})

	t.Run("serves index.html.gz on SPA fallback and direct /index.html", func(t *testing.T) {
		for _, target := range []string{"/topology", "/index.html"} {
			// gzip client
			reqGz := httptest.NewRequest(http.MethodGet, target, nil)
			reqGz.Header.Set("Accept-Encoding", "gzip")
			wGz := httptest.NewRecorder()
			router.ServeHTTP(wGz, reqGz)

			if wGz.Code != http.StatusOK {
				t.Fatalf("%s (gzip): expected 200 OK, got %d", target, wGz.Code)
			}
			if got := wGz.Header().Get("Content-Encoding"); got != "gzip" {
				t.Fatalf("%s (gzip): expected Content-Encoding=gzip, got %q", target, got)
			}
			if cc := wGz.Header().Get("Cache-Control"); cc != "no-cache" {
				t.Fatalf("%s (gzip): expected Cache-Control=no-cache, got %q", target, cc)
			}
			if ct := wGz.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
				t.Fatalf("%s (gzip): expected text/html Content-Type, got %q", target, ct)
			}
			assertSecurityHeadersPresent(t, wGz)
			if got := mustGunzipBytes(t, wGz.Body.Bytes()); got != rawHTML {
				t.Fatalf("%s (gzip): html mismatch: got %q", target, got)
			}

			// plain client
			reqPlain := httptest.NewRequest(http.MethodGet, target, nil)
			wPlain := httptest.NewRecorder()
			router.ServeHTTP(wPlain, reqPlain)

			if wPlain.Code != http.StatusOK {
				t.Fatalf("%s (plain): expected 200 OK, got %d", target, wPlain.Code)
			}
			if got := wPlain.Header().Get("Content-Encoding"); got != "" {
				t.Fatalf("%s (plain): expected empty Content-Encoding, got %q", target, got)
			}
			if cc := wPlain.Header().Get("Cache-Control"); cc != "no-cache" {
				t.Fatalf("%s (plain): expected Cache-Control=no-cache, got %q", target, cc)
			}
			assertSecurityHeadersPresent(t, wPlain)
			if wPlain.Body.String() != rawHTML {
				t.Fatalf("%s (plain): html mismatch: got %q", target, wPlain.Body.String())
			}
		}
	})

	t.Run("serves uncompressed small files as-is without Content-Encoding", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/favicon.svg", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", w.Code)
		}
		if got := w.Header().Get("Content-Encoding"); got != "" {
			t.Fatalf("expected empty Content-Encoding for uncompressed file, got %q", got)
		}
		if w.Body.String() != rawSVG {
			t.Fatalf("expected raw svg, got %q", w.Body.String())
		}
	})

	t.Run("returns ETag and 304 Not Modified on matching If-None-Match", func(t *testing.T) {
		for _, target := range []string{"/topology", "/favicon.svg"} {
			req1 := httptest.NewRequest(http.MethodGet, target, nil)
			req1.Header.Set("Accept-Encoding", "gzip")
			w1 := httptest.NewRecorder()
			router.ServeHTTP(w1, req1)

			if w1.Code != http.StatusOK {
				t.Fatalf("%s first request: expected 200, got %d", target, w1.Code)
			}
			etag := w1.Header().Get("ETag")
			if etag == "" {
				t.Fatalf("%s first request: expected non-empty ETag", target)
			}

			req2 := httptest.NewRequest(http.MethodGet, target, nil)
			req2.Header.Set("Accept-Encoding", "gzip")
			req2.Header.Set("If-None-Match", etag)
			w2 := httptest.NewRecorder()
			router.ServeHTTP(w2, req2)

			if w2.Code != http.StatusNotModified {
				t.Fatalf("%s conditional request: expected 304, got %d", target, w2.Code)
			}
			if w2.Body.Len() != 0 {
				t.Fatalf("%s conditional request: expected empty body, got %d bytes", target, w2.Body.Len())
			}
			assertSecurityHeadersPresent(t, w2)

			req3 := httptest.NewRequest(http.MethodGet, target, nil)
			req3.Header.Set("Accept-Encoding", "gzip")
			req3.Header.Set("If-None-Match", `W/"stale-etag"`)
			w3 := httptest.NewRecorder()
			router.ServeHTTP(w3, req3)

			if w3.Code != http.StatusOK {
				t.Fatalf("%s mismatched ETag: expected 200, got %d", target, w3.Code)
			}
		}
	})
}
