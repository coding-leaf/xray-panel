package agent

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"log/slog"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"panel/internal/pkg/safego"
)

const (
	DefaultAgentReleaseBaseURL = "https://github.com/coding-leaf/xray-panel/releases/latest/download"
	maxAgentBinaryBytes        = 64 * 1024 * 1024 // 64 MiB
	maxAgentChecksumsBytes     = 1 * 1024 * 1024  // 1 MiB
	defaultUpgradeHTTPTimeout  = 90 * time.Second
	defaultSmokeTestTimeout    = 5 * time.Second

	elfClass64      = 2
	elfData2LSB     = 1
	elfMachineAMD64 = 62
	elfMachineARM64 = 183
)

// UpgradeParams specifies optional OTA upgrade source overrides.
type UpgradeParams struct {
	DownloadURL    string
	ChecksumsURL   string
	ExpectedSHA256 string
	TargetVersion  string
}

// UpgradeOutcome reports verified metadata after a successful binary replacement.
type UpgradeOutcome struct {
	PreviousVersion  string
	NewVersion       string
	AppliedSHA256    string
	RestartScheduled bool
}

// AgentSelfUpdater upgrades the running xray-agent binary in place with fail-closed verification.
type AgentSelfUpdater interface {
	Upgrade(ctx context.Context, params UpgradeParams) (*UpgradeOutcome, error)
}

// SelfUpdater implements fail-closed Linux amd64/arm64 OTA self-upgrade for xray-agent.
type SelfUpdater struct {
	currentVersion           string
	goos                     string
	goarch                   string
	execPathFn               func() (string, error)
	httpClient               *http.Client
	smokeTestFn              func(ctx context.Context, binPath string) (string, error)
	renameFn                 func(oldpath, newpath string) error
	allowInsecureHTTPForTest bool
}

// NewSelfUpdater constructs a production SelfUpdater for the current running agent binary.
func NewSelfUpdater(currentVersion string) *SelfUpdater {
	u := &SelfUpdater{
		currentVersion: strings.TrimSpace(currentVersion),
		goos:           runtime.GOOS,
		goarch:         runtime.GOARCH,
		execPathFn:     resolveCurrentExecutablePath,
	}
	u.httpClient = u.buildHTTPClient(nil)
	u.smokeTestFn = defaultAgentSmokeTest
	u.renameFn = os.Rename
	return u
}

func resolveCurrentExecutablePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve current executable path failed: %w", err)
	}
	if resolved, evalErr := filepath.EvalSymlinks(exe); evalErr == nil && resolved != "" {
		return resolved, nil
	}
	return exe, nil
}

func (u *SelfUpdater) buildHTTPClient(base *http.Client) *http.Client {
	var client http.Client
	if base != nil {
		client = *base
	}
	if client.Timeout <= 0 {
		client.Timeout = defaultUpgradeHTTPTimeout
	}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if err := u.validateURL(req.URL.String()); err != nil {
			return fmt.Errorf("redirect target rejected: %w", err)
		}
		return nil
	}
	return &client
}

// IsValidSHA256Hex validates that s is an exact 64-character hexadecimal SHA-256 digest.
func IsValidSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// ValidateUpgradeHTTPSURL validates that rawURL is a clean https:// URL without whitespace or control characters.
func ValidateUpgradeHTTPSURL(rawURL string) error {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" || hasControlOrSpace(trimmed) {
		return errors.New("url must not be empty or contain whitespace/control characters")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("invalid url: %w", err)
	}
	if !strings.EqualFold(parsed.Scheme, "https") {
		return errors.New("only https:// urls are allowed")
	}
	if strings.TrimSpace(parsed.Host) == "" {
		return errors.New("url host is required")
	}
	return nil
}

func (u *SelfUpdater) validateURL(rawURL string) error {
	if u.allowInsecureHTTPForTest {
		trimmed := strings.TrimSpace(rawURL)
		if trimmed == "" || hasControlOrSpace(trimmed) {
			return errors.New("url must not be empty or contain whitespace/control characters")
		}
		parsed, err := url.Parse(trimmed)
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
			return errors.New("invalid test url")
		}
		return nil
	}
	return ValidateUpgradeHTTPSURL(rawURL)
}

func siblingChecksumsURL(downloadURL string) (string, error) {
	parsed, err := url.Parse(downloadURL)
	if err != nil {
		return "", err
	}
	dir := path.Dir(parsed.Path)
	if dir == "." || dir == "" {
		parsed.Path = "/checksums.txt"
	} else {
		parsed.Path = path.Join(dir, "checksums.txt")
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

func expectedELFMachine(goarch string) (uint16, error) {
	switch goarch {
	case "amd64":
		return elfMachineAMD64, nil
	case "arm64":
		return elfMachineARM64, nil
	default:
		return 0, fmt.Errorf("unsupported agent architecture: %s", goarch)
	}
}

func verifyELF64Binary(binPath, goarch string) error {
	wantMachine, err := expectedELFMachine(goarch)
	if err != nil {
		return err
	}
	f, err := os.Open(binPath)
	if err != nil {
		return fmt.Errorf("open candidate binary failed: %w", err)
	}
	defer f.Close()

	var hdr [20]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return fmt.Errorf("candidate binary too small to be ELF64: %w", err)
	}
	if hdr[0] != 0x7f || hdr[1] != 'E' || hdr[2] != 'L' || hdr[3] != 'F' {
		return errors.New("candidate binary failed ELF magic check")
	}
	if hdr[4] != elfClass64 {
		return fmt.Errorf("candidate binary is not ELF64 (class=%d)", hdr[4])
	}
	if hdr[5] != elfData2LSB {
		return fmt.Errorf("candidate binary has unexpected ELF endianness (%d)", hdr[5])
	}
	gotMachine := binary.LittleEndian.Uint16(hdr[18:20])
	if gotMachine != wantMachine {
		return fmt.Errorf("candidate binary ELF machine mismatch: got %d, want %d (%s)", gotMachine, wantMachine, goarch)
	}
	return nil
}

func parseChecksumsForAsset(r io.Reader, assetNames ...string) (string, error) {
	want := make(map[string]struct{}, len(assetNames))
	for _, n := range assetNames {
		if trimmed := strings.TrimSpace(n); trimmed != "" {
			want[trimmed] = struct{}{}
		}
	}
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		digest := strings.ToLower(strings.TrimSpace(fields[0]))
		name := strings.TrimPrefix(strings.TrimSpace(fields[1]), "*")
		name = path.Base(strings.ReplaceAll(name, "\\", "/"))
		if !IsValidSHA256Hex(digest) {
			continue
		}
		if _, ok := want[name]; ok {
			return digest, nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("scan checksums failed: %w", err)
	}
	return "", fmt.Errorf("checksum entry not found for %v", assetNames)
}

func parseVersionFromSmokeOutput(output string) string {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) == 0 {
			continue
		}
		if len(fields) >= 2 && strings.Contains(strings.ToLower(fields[0]), "agent") {
			return fields[1]
		}
		return fields[len(fields)-1]
	}
	return ""
}

func defaultAgentSmokeTest(ctx context.Context, binPath string) (string, error) {
	smokeCtx, cancel := context.WithTimeout(ctx, defaultSmokeTestTimeout)
	defer cancel()

	out, err := exec.CommandContext(smokeCtx, binPath, "-version").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("candidate binary -version smoke test failed: %w (output: %s)", err, strings.TrimSpace(string(out)))
	}
	ver := parseVersionFromSmokeOutput(string(out))
	if ver == "" {
		return "", errors.New("candidate binary -version returned empty output")
	}
	return ver, nil
}

func (u *SelfUpdater) fetchExpectedSHA256(ctx context.Context, checksumsURL string, assetNames ...string) (string, error) {
	if err := u.validateURL(checksumsURL); err != nil {
		return "", fmt.Errorf("invalid checksums url: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, checksumsURL, nil)
	if err != nil {
		return "", fmt.Errorf("build checksums request failed: %w", err)
	}
	resp, err := u.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("download checksums failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download checksums returned HTTP %d", resp.StatusCode)
	}
	limited := io.LimitReader(resp.Body, maxAgentChecksumsBytes)
	return parseChecksumsForAsset(limited, assetNames...)
}

// Upgrade downloads, verifies (SHA-256 + ELF64 + -version smoke test), and atomically swaps the agent binary.
func (u *SelfUpdater) Upgrade(ctx context.Context, params UpgradeParams) (*UpgradeOutcome, error) {
	if u.goos != "linux" {
		return nil, fmt.Errorf("agent OTA upgrade is only supported on linux (current: %s)", u.goos)
	}
	if _, err := expectedELFMachine(u.goarch); err != nil {
		return nil, err
	}

	assetName := fmt.Sprintf("xray-agent-linux-%s", u.goarch)
	downloadURL := strings.TrimSpace(params.DownloadURL)
	if downloadURL == "" {
		downloadURL = DefaultAgentReleaseBaseURL + "/" + assetName
	}
	if err := u.validateURL(downloadURL); err != nil {
		return nil, fmt.Errorf("invalid download url: %w", err)
	}

	// Fail-closed SHA-256 resolution: explicit digest or mandatory checksums.txt lookup.
	expectedSHA := strings.ToLower(strings.TrimSpace(params.ExpectedSHA256))
	if expectedSHA != "" {
		if !IsValidSHA256Hex(expectedSHA) {
			return nil, errors.New("expectedSha256 must be a valid 64-character hex SHA-256 digest")
		}
	} else {
		checksumsURL := strings.TrimSpace(params.ChecksumsURL)
		if checksumsURL == "" {
			var err error
			checksumsURL, err = siblingChecksumsURL(downloadURL)
			if err != nil {
				return nil, fmt.Errorf("derive sibling checksums.txt url failed: %w", err)
			}
		}
		parsedURL, _ := url.Parse(downloadURL)
		urlBase := ""
		if parsedURL != nil {
			urlBase = path.Base(parsedURL.Path)
		}
		resolvedSHA, err := u.fetchExpectedSHA256(ctx, checksumsURL, assetName, urlBase)
		if err != nil {
			return nil, fmt.Errorf("fail-closed checksum verification aborted upgrade: %w", err)
		}
		expectedSHA = resolvedSHA
	}

	exePath, err := u.execPathFn()
	if err != nil {
		return nil, err
	}
	exeDir := filepath.Dir(exePath)

	// Stage temp binary in the SAME directory as exePath to prevent EXDEV on atomic rename.
	tmpFile, err := os.CreateTemp(exeDir, ".xray-agent-upgrade-*.tmp")
	if err != nil {
		return nil, fmt.Errorf("create temp upgrade file in %s failed: %w", exeDir, err)
	}
	tmpPath := tmpFile.Name()
	tmpRemoved := false
	cleanupTmp := func() {
		if !tmpRemoved {
			_ = os.Remove(tmpPath)
			tmpRemoved = true
		}
	}
	defer cleanupTmp()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		_ = tmpFile.Close()
		return nil, fmt.Errorf("build download request failed: %w", err)
	}
	resp, err := u.httpClient.Do(req)
	if err != nil {
		_ = tmpFile.Close()
		return nil, fmt.Errorf("download agent binary failed: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		_ = tmpFile.Close()
		return nil, fmt.Errorf("download agent binary returned HTTP %d", resp.StatusCode)
	}

	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(tmpFile, hasher), io.LimitReader(resp.Body, maxAgentBinaryBytes+1))
	_ = resp.Body.Close()
	closeErr := tmpFile.Close()
	if copyErr != nil {
		return nil, fmt.Errorf("stream agent binary failed: %w", copyErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close temp binary failed: %w", closeErr)
	}
	if written == 0 {
		return nil, errors.New("downloaded agent binary is empty")
	}
	if written > maxAgentBinaryBytes {
		return nil, fmt.Errorf("downloaded agent binary exceeds %d byte limit", maxAgentBinaryBytes)
	}

	actualSHA := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(actualSHA, expectedSHA) {
		return nil, fmt.Errorf("sha256 checksum mismatch: got %s, expected %s", actualSHA, expectedSHA)
	}

	if err := verifyELF64Binary(tmpPath, u.goarch); err != nil {
		return nil, err
	}
	if err := os.Chmod(tmpPath, 0755); err != nil {
		return nil, fmt.Errorf("chmod candidate binary failed: %w", err)
	}

	newVersion, err := u.smokeTestFn(ctx, tmpPath)
	if err != nil {
		return nil, err
	}
	if newVersion == "" {
		newVersion = strings.TrimSpace(params.TargetVersion)
	}

	rename := u.renameFn
	if rename == nil {
		rename = os.Rename
	}

	// Atomic replace with .bak backup and automatic rollback on failure.
	bakPath := exePath + ".bak"
	_ = os.Remove(bakPath)
	if err := rename(exePath, bakPath); err != nil {
		return nil, fmt.Errorf("backup existing agent binary failed: %w", err)
	}
	if err := rename(tmpPath, exePath); err != nil {
		if rollbackErr := rename(bakPath, exePath); rollbackErr != nil {
			slog.Error("Agent binary atomic swap failed and rollback also failed",
				slog.String("exe_path", exePath),
				slog.String("bak_path", bakPath),
				slog.String("swap_error", err.Error()),
				slog.String("rollback_error", rollbackErr.Error()),
			)
			return nil, fmt.Errorf("atomic swap agent binary failed: %w; rollback from %s ALSO failed: %w", err, bakPath, rollbackErr)
		}
		return nil, fmt.Errorf("atomic swap agent binary failed (rolled back): %w", err)
	}
	tmpRemoved = true

	return &UpgradeOutcome{
		PreviousVersion:  u.currentVersion,
		NewVersion:       newVersion,
		AppliedSHA256:    actualSHA,
		RestartScheduled: true,
	}, nil
}

// ScheduleSelfSIGTERM sends SIGTERM to the current process after delay so systemd restarts the upgraded binary.
func ScheduleSelfSIGTERM(delay time.Duration) {
	if delay <= 0 {
		delay = time.Second
	}
	time.AfterFunc(delay, func() {
		defer safego.Recover("agent.self_sigterm", nil)
		proc, err := os.FindProcess(os.Getpid())
		if err != nil {
			slog.Error("Failed to find current process for OTA restart", slog.String("error", err.Error()))
			return
		}
		slog.Info("Sending SIGTERM to self to complete xray-agent OTA restart")
		if err := proc.Signal(syscall.SIGTERM); err != nil {
			slog.Error("Failed to send SIGTERM to self for OTA restart", slog.String("error", err.Error()))
		}
	})
}
