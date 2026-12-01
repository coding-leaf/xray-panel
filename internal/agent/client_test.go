package agent

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestClient_DefaultTransportAndGzipDecompression(t *testing.T) {
	var seenAcceptEncoding string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAcceptEncoding = r.Header.Get("Accept-Encoding")
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Encoding", "gzip")
		gz := gzip.NewWriter(w)
		defer gz.Close()
		_ = json.NewEncoder(gz).Encode(SyncResponse{
			OK:              true,
			DesiredState:    DesiredStateActive,
			SyncIntervalSec: 60,
			ConfigUnchanged: true,
			UsersUnchanged:  true,
		})
	}))
	defer srv.Close()

	client, err := NewClient(srv.URL, "test-token", nil)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	tr, ok := client.httpClient.Transport.(*http.Transport)
	if !ok || tr == nil {
		t.Fatalf("expected independent *http.Transport, got %T", client.httpClient.Transport)
	}
	if tr == http.DefaultTransport {
		t.Fatalf("expected dedicated *http.Transport distinct from http.DefaultTransport")
	}
	if tr.DisableCompression {
		t.Fatalf("expected DisableCompression=false so gzip responses are decompressed")
	}
	if tr.MaxIdleConnsPerHost <= 0 || tr.IdleConnTimeout != 90*time.Second {
		t.Fatalf("unexpected transport pool/idle settings: MaxIdleConnsPerHost=%d IdleConnTimeout=%v", tr.MaxIdleConnsPerHost, tr.IdleConnTimeout)
	}

	resp, err := client.Sync(context.Background(), &SyncRequest{AgentVersion: "1.0.0"})
	if err != nil {
		t.Fatalf("Sync with gzip response failed: %v", err)
	}
	if !resp.OK || !resp.ConfigUnchanged {
		t.Fatalf("unexpected decoded gzip response: %+v", resp)
	}
	if seenAcceptEncoding == "" {
		t.Fatalf("expected Accept-Encoding header sent by transport")
	}
}
