package service

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"panel/internal/pkg/geodata"
)

type mockCoreController struct {
	version string
	err     error
}

func (m *mockCoreController) GetVersion(ctx context.Context) (string, error) {
	return m.version, m.err
}

func (m *mockCoreController) RestartService(ctx context.Context) error {
	return m.err
}

func TestGeoDataService_GetStatus(t *testing.T) {
	tmpDir := t.TempDir()
	mockCtrl := &mockCoreController{version: "Xray 1.8.24"}

	svc := NewGeoDataService(tmpDir+"/xray", mockCtrl, nil)

	status, err := svc.GetStatus(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if status.CoreVersion != "Xray 1.8.24" {
		t.Errorf("expected core version 'Xray 1.8.24', got '%s'", status.CoreVersion)
	}

	prog := svc.GetProgress()
	if prog.IsUpdating {
		t.Errorf("expected IsUpdating to be false initially")
	}
}

func TestGeoDataService_CustomGeoDataDirFromSettings(t *testing.T) {
	tmpDir := t.TempDir()
	customDir := tmpDir + "/custom_geodata"
	mockCtrl := &mockCoreController{version: "Xray 1.8.24"}
	repo := &mockSettingRepo{
		data: map[string]string{
			"xray_geodata_dir": customDir,
		},
	}

	svc := NewGeoDataService(tmpDir+"/xray", mockCtrl, repo)

	status, err := svc.GetStatus(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if status.TargetDirectory != customDir {
		t.Errorf("expected TargetDirectory to be %q, got %q", customDir, status.TargetDirectory)
	}
}

func TestGeoDataService_WithGeoDataDir_ImmutableAtRuntime(t *testing.T) {
	tmpDir := t.TempDir()
	lockedDir := filepath.Join(tmpDir, "locked-geo")
	repo := &mockSettingRepo{data: map[string]string{
		"xray_geodata_dir": filepath.Join(tmpDir, "stale-db-dir"),
	}}
	svc := NewGeoDataService(filepath.Join(tmpDir, "xray"), nil, repo).WithGeoDataDir(lockedDir)
	repo.data["xray_geodata_dir"] = filepath.Join(tmpDir, "mutated-at-runtime")

	status, err := svc.GetStatus(context.Background())
	if err != nil {
		t.Fatalf("GetStatus failed: %v", err)
	}
	if status.TargetDirectory != lockedDir {
		t.Fatalf("expected locked immutable geoDataDir %q, got %q", lockedDir, status.TargetDirectory)
	}
}

func TestGeoDataService_NewHTTPClientTimeouts(t *testing.T) {
	client := geodata.NewHTTPClient(defaultGeoDataHTTPTimeout)
	if client.Timeout < 120*time.Second {
		t.Fatalf("expected generous total client timeout >= 120s, got %v", client.Timeout)
	}
	tr, ok := client.Transport.(*http.Transport)
	if !ok || tr == nil {
		t.Fatalf("expected *http.Transport, got %T", client.Transport)
	}
	if tr.TLSHandshakeTimeout != 15*time.Second {
		t.Fatalf("expected TLSHandshakeTimeout=15s, got %v", tr.TLSHandshakeTimeout)
	}
	if tr.ResponseHeaderTimeout != 30*time.Second {
		t.Fatalf("expected ResponseHeaderTimeout=30s, got %v", tr.ResponseHeaderTimeout)
	}
	if tr.DialContext == nil {
		t.Fatal("expected DialContext to be configured")
	}
}

func TestGeoDataService_DownloadWithProgress_SuccessMinSizeAndCancel(t *testing.T) {
	validPayload := bytes.Repeat([]byte("G"), int(geodata.DefaultMinFileSize)+2048)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/fail":
			w.WriteHeader(http.StatusInternalServerError)
		case "/small-html":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<html><body>Rate Limited</body></html>"))
		case "/ok":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(validPayload)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	tmpDir := t.TempDir()
	svc := NewGeoDataService(filepath.Join(tmpDir, "xray"), nil, nil)
	client := srv.Client()

	// 1. Primary returns small HTML page -> falls back to valid mirror and renames cleanly.
	destOK := filepath.Join(tmpDir, "geoip.dat")
	if err := svc.downloadWithProgress(context.Background(), client, []string{srv.URL + "/small-html", srv.URL + "/ok"}, destOK, 10, 48, "geoip.dat"); err != nil {
		t.Fatalf("downloadWithProgress failed: %v", err)
	}
	gotBytes, err := os.ReadFile(destOK)
	if err != nil {
		t.Fatalf("read downloaded file failed: %v", err)
	}
	if !bytes.Equal(gotBytes, validPayload) {
		t.Fatalf("unexpected downloaded content length=%d", len(gotBytes))
	}
	if _, err := os.Stat(destOK + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("expected temp file to be renamed away, stat err=%v", err)
	}

	// 2. Small HTML error page rejected when no valid mirror exists.
	destSmall := filepath.Join(tmpDir, "small.dat")
	if err := svc.downloadWithProgress(context.Background(), client, []string{srv.URL + "/small-html"}, destSmall, 50, 95, "geosite.dat"); err == nil || !strings.Contains(err.Error(), "below minimum") {
		t.Fatalf("expected below minimum error for small HTML response, got: %v", err)
	}
	if _, err := os.Stat(destSmall); !os.IsNotExist(err) {
		t.Fatalf("expected rejected small download not to create destination file, stat err=%v", err)
	}

	// 3. HTTP 500 error cleans up and does not create destination.
	destFail := filepath.Join(tmpDir, "geosite.dat")
	if err := svc.downloadWithProgress(context.Background(), client, []string{srv.URL + "/fail"}, destFail, 50, 95, "geosite.dat"); err == nil {
		t.Fatal("expected error for HTTP 500 response")
	}
	if _, err := os.Stat(destFail); !os.IsNotExist(err) {
		t.Fatalf("expected failed download not to create destination file, stat err=%v", err)
	}

	// 4. Context cancellation aborts immediately.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := svc.downloadWithProgress(canceledCtx, client, []string{srv.URL + "/ok"}, filepath.Join(tmpDir, "canceled.dat"), 10, 48, "geoip.dat"); err == nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled error, got: %v", err)
	}
}

func TestGeoDataService_ShutdownCancelsInFlightUpdate(t *testing.T) {
	tmpDir := t.TempDir()
	rootCtx, rootCancel := context.WithCancel(context.Background())
	defer rootCancel()

	svc := NewGeoDataService(filepath.Join(tmpDir, "xray"), nil, nil).
		WithGeoDataDir(tmpDir).
		WithLifecycleContext(rootCtx)

	if err := svc.TriggerUpdate(); err != nil {
		t.Fatalf("TriggerUpdate failed: %v", err)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := svc.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}

	if err := svc.TriggerUpdate(); err == nil {
		t.Fatalf("expected TriggerUpdate after Shutdown to fail")
	}
}

type panicCoreController struct{}

func (panicCoreController) GetVersion(ctx context.Context) (string, error) {
	return "Xray 1.8.24", nil
}

func (panicCoreController) RestartService(ctx context.Context) error {
	panic("simulated restart panic")
}

func TestGeoDataService_RestartFailureSetsErrorState(t *testing.T) {
	validPayload := bytes.Repeat([]byte("G"), int(geodata.DefaultMinFileSize)+1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(validPayload)
	}))
	defer srv.Close()

	origGeoIP := geodata.DefaultGeoIPURLs
	origGeoSite := geodata.DefaultGeoSiteURLs
	geodata.DefaultGeoIPURLs = []string{srv.URL + "/geoip.dat"}
	geodata.DefaultGeoSiteURLs = []string{srv.URL + "/geosite.dat"}
	t.Cleanup(func() {
		geodata.DefaultGeoIPURLs = origGeoIP
		geodata.DefaultGeoSiteURLs = origGeoSite
	})

	tmpDir := t.TempDir()
	mockCtrl := &mockCoreController{
		version: "Xray 1.8.24",
		err:     errors.New("systemd restart failed"),
	}
	svc := NewGeoDataService(filepath.Join(tmpDir, "xray"), mockCtrl, nil).WithGeoDataDir(tmpDir)

	if err := svc.TriggerUpdate(); err != nil {
		t.Fatalf("TriggerUpdate failed: %v", err)
	}
	svc.workerWG.Wait()

	prog := svc.GetProgress()
	if prog.IsUpdating {
		t.Fatalf("expected IsUpdating=false after restart failure, got %+v", prog)
	}
	if prog.Step != "error" {
		t.Fatalf("expected Step=error after restart failure, got %+v", prog)
	}
	if prog.Percentage == 100 {
		t.Fatalf("expected Percentage not to claim 100 on restart failure, got %+v", prog)
	}
	if !strings.Contains(prog.Error, "systemd restart failed") {
		t.Fatalf("expected restart error message in progress.Error, got %+v", prog)
	}
}

func TestGeoDataService_WorkerPanicClearsIsUpdatingAndRecordsError(t *testing.T) {
	validPayload := bytes.Repeat([]byte("G"), int(geodata.DefaultMinFileSize)+1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(validPayload)
	}))
	defer srv.Close()

	origGeoIP := geodata.DefaultGeoIPURLs
	origGeoSite := geodata.DefaultGeoSiteURLs
	geodata.DefaultGeoIPURLs = []string{srv.URL + "/geoip.dat"}
	geodata.DefaultGeoSiteURLs = []string{srv.URL + "/geosite.dat"}
	t.Cleanup(func() {
		geodata.DefaultGeoIPURLs = origGeoIP
		geodata.DefaultGeoSiteURLs = origGeoSite
	})

	tmpDir := t.TempDir()
	svc := NewGeoDataService(filepath.Join(tmpDir, "xray"), panicCoreController{}, nil).WithGeoDataDir(tmpDir)

	if err := svc.TriggerUpdate(); err != nil {
		t.Fatalf("TriggerUpdate failed: %v", err)
	}
	svc.workerWG.Wait()

	prog := svc.GetProgress()
	if prog.IsUpdating {
		t.Fatalf("expected IsUpdating=false after worker panic, got %+v", prog)
	}
	if prog.Step != "error" {
		t.Fatalf("expected Step=error after worker panic, got %+v", prog)
	}
	if !strings.Contains(prog.Error, "simulated restart panic") {
		t.Fatalf("expected panic description in progress.Error, got %+v", prog)
	}
}

func TestGeoDataService_MkdirAllFailureSetsErrorState(t *testing.T) {
	tmpDir := t.TempDir()
	blockingFile := filepath.Join(tmpDir, "not-a-dir")
	if err := os.WriteFile(blockingFile, []byte("x"), 0o600); err != nil {
		t.Fatalf("create blocking file failed: %v", err)
	}
	badDir := filepath.Join(blockingFile, "subdir")

	svc := NewGeoDataService(filepath.Join(tmpDir, "xray"), nil, nil).WithGeoDataDir(badDir)
	if err := svc.TriggerUpdate(); err != nil {
		t.Fatalf("TriggerUpdate failed: %v", err)
	}
	svc.workerWG.Wait()

	prog := svc.GetProgress()
	if prog.IsUpdating || prog.Step != "error" || prog.Error == "" {
		t.Fatalf("expected error state on MkdirAll failure, got %+v", prog)
	}
}

