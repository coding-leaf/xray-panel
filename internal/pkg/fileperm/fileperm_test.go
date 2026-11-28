package fileperm

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestResolveLinuxTarget_AllBranches(t *testing.T) {
	t.Run("non-root euid returns 0600 without chown", func(t *testing.T) {
		got := resolveLinuxTarget("/usr/local/etc/xray/config.json", "xray", linuxResolverDeps{
			geteuid: func() int { return 1000 },
			lookupServiceUserGroup: func(string) (string, string, error) {
				t.Fatal("systemctl should not be called when euid != 0")
				return "", "", nil
			},
		})
		want := TargetOwnership{Mode: 0o600}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("root with User=xray Group=xray returns 0640 root:xray", func(t *testing.T) {
		var queriedService string
		got := resolveLinuxTarget("/usr/local/etc/xray/config.json", "", linuxResolverDeps{
			geteuid: func() int { return 0 },
			lookupServiceUserGroup: func(svc string) (string, string, error) {
				queriedService = svc
				return "xray", "xray", nil
			},
			lookupGroupID: func(group string) (int, error) {
				if group != "xray" {
					t.Fatalf("unexpected group lookup: %q", group)
				}
				return 995, nil
			},
			lookupUserPrimaryGID: func(string) (int, error) {
				t.Fatal("should prefer explicit group lookup when Group is set")
				return 0, nil
			},
		})
		if queriedService != "xray" {
			t.Fatalf("expected default serviceName 'xray', got %q", queriedService)
		}
		want := TargetOwnership{Mode: 0o640, Chown: true, UID: 0, GID: 995}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("root with User=nobody and empty Group uses primary GID", func(t *testing.T) {
		got := resolveLinuxTarget("/usr/local/etc/xray/config.json", "xray-custom", linuxResolverDeps{
			geteuid: func() int { return 0 },
			lookupServiceUserGroup: func(svc string) (string, string, error) {
				if svc != "xray-custom" {
					t.Fatalf("unexpected serviceName %q", svc)
				}
				return "nobody", "", nil
			},
			lookupGroupID: func(string) (int, error) {
				t.Fatal("should not call lookupGroupID when Group is empty")
				return 0, nil
			},
			lookupUserPrimaryGID: func(user string) (int, error) {
				if user != "nobody" {
					t.Fatalf("unexpected user lookup: %q", user)
				}
				return 65534, nil
			},
		})
		want := TargetOwnership{Mode: 0o640, Chown: true, UID: 0, GID: 65534}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("root with User=root returns 0600 root:root", func(t *testing.T) {
		got := resolveLinuxTarget("/usr/local/etc/xray/config.json", "xray", linuxResolverDeps{
			geteuid: func() int { return 0 },
			lookupServiceUserGroup: func(string) (string, string, error) {
				return "root", "root", nil
			},
		})
		want := TargetOwnership{Mode: 0o600, Chown: true, UID: 0, GID: 0}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("root with empty User returns 0600 root:root", func(t *testing.T) {
		got := resolveLinuxTarget("/usr/local/etc/xray/config.json", "xray", linuxResolverDeps{
			geteuid: func() int { return 0 },
			lookupServiceUserGroup: func(string) (string, string, error) {
				return "", "", nil
			},
		})
		want := TargetOwnership{Mode: 0o600, Chown: true, UID: 0, GID: 0}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("systemctl failure preserves existing non-root gid at 0640", func(t *testing.T) {
		got := resolveLinuxTarget("/usr/local/etc/xray/config.json", "xray", linuxResolverDeps{
			geteuid: func() int { return 0 },
			lookupServiceUserGroup: func(string) (string, string, error) {
				return "", "", errors.New("systemd not running")
			},
			statOwner: func(string) (int, int, bool) {
				return 0, 998, true
			},
		})
		want := TargetOwnership{Mode: 0o640, Chown: true, UID: 0, GID: 998}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("systemctl failure preserves existing non-root uid with gid 0 at 0600", func(t *testing.T) {
		got := resolveLinuxTarget("/usr/local/etc/xray/config.json", "xray", linuxResolverDeps{
			geteuid: func() int { return 0 },
			lookupServiceUserGroup: func(string) (string, string, error) {
				return "", "", errors.New("systemd not running")
			},
			statOwner: func(string) (int, int, bool) {
				return 1001, 0, true
			},
		})
		want := TargetOwnership{Mode: 0o600, Chown: true, UID: 1001, GID: 0}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("systemctl failure falls back to xray group lookup", func(t *testing.T) {
		got := resolveLinuxTarget("/usr/local/etc/xray/config.json", "xray", linuxResolverDeps{
			geteuid: func() int { return 0 },
			lookupServiceUserGroup: func(string) (string, string, error) {
				return "", "", errors.New("systemd not running")
			},
			statOwner: func(string) (int, int, bool) {
				return 0, 0, true
			},
			lookupGroupID: func(group string) (int, error) {
				if group != "xray" {
					t.Fatalf("expected xray group lookup, got %q", group)
				}
				return 997, nil
			},
		})
		want := TargetOwnership{Mode: 0o640, Chown: true, UID: 0, GID: 997}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("systemctl and lookup failures warn and tighten to 0600", func(t *testing.T) {
		var logBuf bytes.Buffer
		origLogger := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))
		defer slog.SetDefault(origLogger)

		got := resolveLinuxTarget("/usr/local/etc/xray/config.json", "xray", linuxResolverDeps{
			geteuid: func() int { return 0 },
			lookupServiceUserGroup: func(string) (string, string, error) {
				return "", "", errors.New("systemd not running")
			},
			statOwner: func(string) (int, int, bool) {
				return 0, 0, false
			},
			lookupGroupID: func(string) (int, error) {
				return 0, errors.New("no such group")
			},
		})
		want := TargetOwnership{Mode: 0o600}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
		if !strings.Contains(logBuf.String(), "Unable to determine xray service user/group; tightening config to 0600") {
			t.Fatalf("expected warning log, got: %q", logBuf.String())
		}
	})

	t.Run("systemctl non-root lookup failure falls through to existing file gid", func(t *testing.T) {
		got := resolveLinuxTarget("/usr/local/etc/xray/config.json", "xray", linuxResolverDeps{
			geteuid: func() int { return 0 },
			lookupServiceUserGroup: func(string) (string, string, error) {
				return "xray", "xray", nil
			},
			lookupGroupID: func(string) (int, error) {
				return 0, errors.New("lookup failed")
			},
			statOwner: func(string) (int, int, bool) {
				return 0, 991, true
			},
		})
		want := TargetOwnership{Mode: 0o640, Chown: true, UID: 0, GID: 991}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})
}

func TestApplyOwnership(t *testing.T) {
	t.Run("chown error is propagated and skips chmod", func(t *testing.T) {
		chownErr := errors.New("operation not permitted")
		chmodCalled := false
		err := applyOwnership(
			"/tmp/config.json",
			TargetOwnership{Mode: 0o640, Chown: true, UID: 0, GID: 999},
			func(path string, uid, gid int) error {
				if uid != 0 || gid != 999 {
					t.Fatalf("unexpected uid/gid: %d:%d", uid, gid)
				}
				return chownErr
			},
			func(string, os.FileMode) error {
				chmodCalled = true
				return nil
			},
		)
		if !errors.Is(err, chownErr) {
			t.Fatalf("expected chown error, got %v", err)
		}
		if chmodCalled {
			t.Fatal("chmod should not be called when chown fails")
		}
	})

	t.Run("chmod error is propagated", func(t *testing.T) {
		chmodErr := errors.New("chmod failed")
		err := applyOwnership(
			"/tmp/config.json",
			TargetOwnership{Mode: 0o600},
			func(string, int, int) error {
				t.Fatal("chown should not be called when Chown is false")
				return nil
			},
			func(string, os.FileMode) error {
				return chmodErr
			},
		)
		if !errors.Is(err, chmodErr) {
			t.Fatalf("expected chmod error, got %v", err)
		}
	})

	t.Run("chown then chmod succeeds in order", func(t *testing.T) {
		var steps []string
		err := applyOwnership(
			"/tmp/config.json",
			TargetOwnership{Mode: 0o640, Chown: true, UID: 0, GID: 500},
			func(path string, uid, gid int) error {
				steps = append(steps, "chown")
				return nil
			},
			func(path string, mode os.FileMode) error {
				if mode != 0o640 {
					t.Fatalf("unexpected mode: %#o", mode)
				}
				steps = append(steps, "chmod")
				return nil
			},
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(steps) != 2 || steps[0] != "chown" || steps[1] != "chmod" {
			t.Fatalf("unexpected execution order: %v", steps)
		}
	})

	t.Run("real file ApplyOwnership succeeds", func(t *testing.T) {
		f := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(f, []byte("{}"), 0o644); err != nil {
			t.Fatalf("write file: %v", err)
		}
		if err := ApplyOwnership(f, TargetOwnership{Mode: 0o600}); err != nil {
			t.Fatalf("ApplyOwnership failed: %v", err)
		}
		if runtime.GOOS != "windows" {
			info, err := os.Stat(f)
			if err != nil {
				t.Fatalf("stat file: %v", err)
			}
			if info.Mode().Perm() != 0o600 {
				t.Fatalf("expected 0600, got %#o", info.Mode().Perm())
			}
		}
	})
}

func TestParseSystemdUserGroupOutput(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		wantUser  string
		wantGroup string
	}{
		{
			name:      "standard order User then Group",
			raw:       "User=xray\nGroup=xray\n",
			wantUser:  "xray",
			wantGroup: "xray",
		},
		{
			name:      "empty Group with User set",
			raw:       "User=nobody\nGroup=\n",
			wantUser:  "nobody",
			wantGroup: "",
		},
		{
			name:      "reversed order Group before User",
			raw:       "Group=nogroup\r\nUser=nobody\r\n",
			wantUser:  "nobody",
			wantGroup: "nogroup",
		},
		{
			name:      "empty User with Group set",
			raw:       "User=\nGroup=xray\n",
			wantUser:  "",
			wantGroup: "xray",
		},
		{
			name:      "both empty",
			raw:       "User=\nGroup=\n",
			wantUser:  "",
			wantGroup: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u, g := parseSystemdUserGroupOutput(tc.raw)
			if u != tc.wantUser || g != tc.wantGroup {
				t.Fatalf("parseSystemdUserGroupOutput(%q) = (%q, %q), want (%q, %q)", tc.raw, u, g, tc.wantUser, tc.wantGroup)
			}
		})
	}
}

func TestResolveXrayConfigTarget_NonRootOrNonLinux(t *testing.T) {
	if runtime.GOOS == "linux" && os.Geteuid() == 0 {
		t.Skip("running as root on Linux")
	}
	target := ResolveXrayConfigTarget(filepath.Join(t.TempDir(), "config.json"), "xray")
	if target.Mode != 0o600 || target.Chown {
		t.Fatalf("expected {Mode: 0600, Chown: false}, got %+v", target)
	}
}
