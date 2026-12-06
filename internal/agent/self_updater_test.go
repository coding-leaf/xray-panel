package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildFakeELF64Binary(machine uint16, payload string) []byte {
	buf := make([]byte, 64)
	copy(buf[0:4], []byte{0x7f, 'E', 'L', 'F'})
	buf[4] = elfClass64
	buf[5] = elfData2LSB
	binary.LittleEndian.PutUint16(buf[18:20], machine)
	return append(buf, []byte(payload)...)
}

func sha256HexBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestSelfUpdater_SuccessWithChecksumsAndBackup(t *testing.T) {
	newBin := buildFakeELF64Binary(elfMachineAMD64, "new-agent-v2.11.0")
	newSHA := sha256HexBytes(newBin)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/xray-agent-linux-amd64":
			_, _ = w.Write(newBin)
		case "/releases/checksums.txt":
			_, _ = fmt.Fprintf(w, "%s  xray-agent-linux-amd64\n", newSHA)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	exePath := filepath.Join(dir, "xray-agent")
	origBin := []byte("original-agent-v2.10.0")
	if err := os.WriteFile(exePath, origBin, 0755); err != nil {
		t.Fatalf("write original exe failed: %v", err)
	}

	u := NewSelfUpdater("v2.10.0")
	u.goos = "linux"
	u.goarch = "amd64"
	u.allowInsecureHTTPForTest = true
	u.httpClient = u.buildHTTPClient(srv.Client())
	u.execPathFn = func() (string, error) { return exePath, nil }
	u.smokeTestFn = func(ctx context.Context, binPath string) (string, error) {
		return "v2.11.0", nil
	}

	outcome, err := u.Upgrade(context.Background(), UpgradeParams{
		DownloadURL: srv.URL + "/releases/xray-agent-linux-amd64",
	})
	if err != nil {
		t.Fatalf("Upgrade failed: %v", err)
	}
	if outcome.PreviousVersion != "v2.10.0" || outcome.NewVersion != "v2.11.0" || outcome.AppliedSHA256 != newSHA || !outcome.RestartScheduled {
		t.Fatalf("unexpected outcome: %+v", outcome)
	}

	gotExe, err := os.ReadFile(exePath)
	if err != nil || !bytes.Equal(gotExe, newBin) {
		t.Fatalf("expected replaced binary at %s, err=%v", exePath, err)
	}
	gotBak, err := os.ReadFile(exePath + ".bak")
	if err != nil || !bytes.Equal(gotBak, origBin) {
		t.Fatalf("expected original binary backed up to .bak, err=%v", err)
	}
}

func TestSelfUpdater_FailClosedChecks(t *testing.T) {
	validAMD64 := buildFakeELF64Binary(elfMachineAMD64, "amd64-bin")
	validAMD64SHA := sha256HexBytes(validAMD64)
	validARM64 := buildFakeELF64Binary(elfMachineARM64, "arm64-bin")
	validARM64SHA := sha256HexBytes(validARM64)
	notELF := []byte("definitely not an elf binary payload")
	notELFSHA := sha256HexBytes(notELF)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/amd64":
			_, _ = w.Write(validAMD64)
		case "/arm64":
			_, _ = w.Write(validARM64)
		case "/not-elf":
			_, _ = w.Write(notELF)
		case "/checksums-404":
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	makeUpdater := func(t *testing.T) (*SelfUpdater, string) {
		t.Helper()
		dir := t.TempDir()
		exePath := filepath.Join(dir, "xray-agent")
		if err := os.WriteFile(exePath, []byte("orig"), 0755); err != nil {
			t.Fatalf("seed exe: %v", err)
		}
		u := NewSelfUpdater("v2.10.0")
		u.goos = "linux"
		u.goarch = "amd64"
		u.allowInsecureHTTPForTest = true
		u.httpClient = u.buildHTTPClient(srv.Client())
		u.execPathFn = func() (string, error) { return exePath, nil }
		u.smokeTestFn = func(ctx context.Context, binPath string) (string, error) { return "v2.11.0", nil }
		return u, exePath
	}

	assertUntouched := func(t *testing.T, exePath string) {
		t.Helper()
		raw, err := os.ReadFile(exePath)
		if err != nil || string(raw) != "orig" {
			t.Fatalf("expected original binary untouched, got %q err=%v", string(raw), err)
		}
		entries, _ := os.ReadDir(filepath.Dir(exePath))
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".tmp") {
				t.Fatalf("temp file leaked: %s", e.Name())
			}
		}
	}

	t.Run("rejects non-https url in production mode", func(t *testing.T) {
		u, exePath := makeUpdater(t)
		u.allowInsecureHTTPForTest = false
		u.httpClient = u.buildHTTPClient(srv.Client())
		if _, err := u.Upgrade(context.Background(), UpgradeParams{
			DownloadURL:    "http://example.com/xray-agent-linux-amd64",
			ExpectedSHA256: validAMD64SHA,
		}); err == nil || !strings.Contains(err.Error(), "https") {
			t.Fatalf("expected https enforcement error, got %v", err)
		}
		assertUntouched(t, exePath)
	})

	t.Run("rejects missing checksums.txt fail-closed", func(t *testing.T) {
		u, exePath := makeUpdater(t)
		if _, err := u.Upgrade(context.Background(), UpgradeParams{
			DownloadURL:  srv.URL + "/amd64",
			ChecksumsURL: srv.URL + "/checksums-404",
		}); err == nil || !strings.Contains(err.Error(), "checksum") {
			t.Fatalf("expected checksum failure, got %v", err)
		}
		assertUntouched(t, exePath)
	})

	t.Run("rejects sha256 mismatch", func(t *testing.T) {
		u, exePath := makeUpdater(t)
		if _, err := u.Upgrade(context.Background(), UpgradeParams{
			DownloadURL:    srv.URL + "/amd64",
			ExpectedSHA256: strings.Repeat("a", 64),
		}); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
			t.Fatalf("expected sha256 mismatch error, got %v", err)
		}
		assertUntouched(t, exePath)
	})

	t.Run("rejects non-ELF binary", func(t *testing.T) {
		u, exePath := makeUpdater(t)
		if _, err := u.Upgrade(context.Background(), UpgradeParams{
			DownloadURL:    srv.URL + "/not-elf",
			ExpectedSHA256: notELFSHA,
		}); err == nil || !strings.Contains(err.Error(), "ELF") {
			t.Fatalf("expected ELF magic failure, got %v", err)
		}
		assertUntouched(t, exePath)
	})

	t.Run("rejects wrong ELF architecture (arm64 on amd64)", func(t *testing.T) {
		u, exePath := makeUpdater(t)
		if _, err := u.Upgrade(context.Background(), UpgradeParams{
			DownloadURL:    srv.URL + "/arm64",
			ExpectedSHA256: validARM64SHA,
		}); err == nil || !strings.Contains(err.Error(), "machine mismatch") {
			t.Fatalf("expected ELF machine mismatch error, got %v", err)
		}
		assertUntouched(t, exePath)
	})

	t.Run("aborts cleanly when smoke test fails", func(t *testing.T) {
		u, exePath := makeUpdater(t)
		u.smokeTestFn = func(ctx context.Context, binPath string) (string, error) {
			return "", errors.New("exit status 1: crash")
		}
		if _, err := u.Upgrade(context.Background(), UpgradeParams{
			DownloadURL:    srv.URL + "/amd64",
			ExpectedSHA256: validAMD64SHA,
		}); err == nil || !strings.Contains(err.Error(), "crash") {
			t.Fatalf("expected smoke test failure, got %v", err)
		}
		assertUntouched(t, exePath)
	})
}

func TestSelfUpdater_AtomicSwapRollbackHandling(t *testing.T) {
	validAMD64 := buildFakeELF64Binary(elfMachineAMD64, "amd64-new")
	validAMD64SHA := sha256HexBytes(validAMD64)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(validAMD64)
	}))
	defer srv.Close()

	newTestUpdater := func(t *testing.T) (*SelfUpdater, string) {
		t.Helper()
		dir := t.TempDir()
		exePath := filepath.Join(dir, "xray-agent")
		if err := os.WriteFile(exePath, []byte("original-binary"), 0755); err != nil {
			t.Fatalf("write original exe: %v", err)
		}
		u := NewSelfUpdater("v2.10.0")
		u.goos = "linux"
		u.goarch = "amd64"
		u.allowInsecureHTTPForTest = true
		u.httpClient = u.buildHTTPClient(srv.Client())
		u.execPathFn = func() (string, error) { return exePath, nil }
		u.smokeTestFn = func(ctx context.Context, binPath string) (string, error) { return "v2.11.0", nil }
		return u, exePath
	}

	t.Run("swap fails and rollback succeeds", func(t *testing.T) {
		u, exePath := newTestUpdater(t)
		swapErr := errors.New("simulated swap failure")
		call := 0
		u.renameFn = func(oldpath, newpath string) error {
			call++
			if call == 2 {
				return swapErr
			}
			return os.Rename(oldpath, newpath)
		}

		_, err := u.Upgrade(context.Background(), UpgradeParams{
			DownloadURL:    srv.URL + "/amd64",
			ExpectedSHA256: validAMD64SHA,
		})
		if err == nil {
			t.Fatal("expected swap error, got nil")
		}
		if !errors.Is(err, swapErr) {
			t.Fatalf("expected wrapped swapErr, got %v", err)
		}
		if !strings.Contains(err.Error(), "(rolled back)") || strings.Contains(err.Error(), "ALSO failed") {
			t.Fatalf("expected rolled back message, got %v", err)
		}
		raw, readErr := os.ReadFile(exePath)
		if readErr != nil || string(raw) != "original-binary" {
			t.Fatalf("expected original binary restored, got %q err=%v", string(raw), readErr)
		}
	})

	t.Run("swap fails and rollback also fails", func(t *testing.T) {
		u, _ := newTestUpdater(t)
		swapErr := errors.New("simulated swap failure")
		rollbackErr := errors.New("simulated rollback permission denied")
		call := 0
		u.renameFn = func(oldpath, newpath string) error {
			call++
			switch call {
			case 1:
				return os.Rename(oldpath, newpath)
			case 2:
				return swapErr
			case 3:
				return rollbackErr
			default:
				return os.Rename(oldpath, newpath)
			}
		}

		_, err := u.Upgrade(context.Background(), UpgradeParams{
			DownloadURL:    srv.URL + "/amd64",
			ExpectedSHA256: validAMD64SHA,
		})
		if err == nil {
			t.Fatal("expected error when swap and rollback both fail, got nil")
		}
		if !errors.Is(err, swapErr) || !errors.Is(err, rollbackErr) {
			t.Fatalf("expected both swapErr and rollbackErr wrapped, got %v", err)
		}
		if strings.Contains(err.Error(), "(rolled back)") {
			t.Fatalf("must NEVER falsely claim (rolled back) when rollback failed: %v", err)
		}
		if !strings.Contains(err.Error(), "ALSO failed") {
			t.Fatalf("expected error to state rollback ALSO failed, got %v", err)
		}
	})
}
