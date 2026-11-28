package fileperm

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
)

// TargetOwnership describes the least-privilege file mode and optional POSIX ownership for Xray config files.
type TargetOwnership struct {
	Mode  os.FileMode
	Chown bool
	UID   int
	GID   int
}

type linuxResolverDeps struct {
	geteuid                func() int
	lookupServiceUserGroup func(serviceName string) (user string, group string, err error)
	lookupGroupID          func(groupName string) (int, error)
	lookupUserPrimaryGID   func(username string) (int, error)
	statOwner              func(path string) (uid int, gid int, ok bool)
}

// ApplyOwnership applies TargetOwnership to path (POSIX chown when requested on Linux, then chmod).
func ApplyOwnership(path string, target TargetOwnership) error {
	return applyOwnership(path, target, platformChown, os.Chmod)
}

func applyOwnership(
	path string,
	target TargetOwnership,
	chownFn func(string, int, int) error,
	chmodFn func(string, os.FileMode) error,
) error {
	if target.Chown && chownFn != nil {
		if err := chownFn(path, target.UID, target.GID); err != nil {
			return fmt.Errorf("chown %s (%d:%d): %w", path, target.UID, target.GID, err)
		}
	}
	mode := target.Mode
	if mode == 0 {
		mode = 0o600
	}
	if err := chmodFn(path, mode); err != nil {
		return fmt.Errorf("chmod %s (%#o): %w", path, mode, err)
	}
	return nil
}

func parseSystemdUserGroupOutput(out string) (userName, groupName string) {
	for _, rawLine := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(key) {
		case "User":
			userName = strings.TrimSpace(val)
		case "Group":
			groupName = strings.TrimSpace(val)
		}
	}
	return userName, groupName
}

func resolveLinuxTarget(configPath, serviceName string, deps linuxResolverDeps) TargetOwnership {
	if deps.geteuid == nil || deps.geteuid() != 0 {
		return TargetOwnership{Mode: 0o600}
	}

	svc := strings.TrimSpace(serviceName)
	if svc == "" {
		svc = "xray"
	}

	if deps.lookupServiceUserGroup != nil {
		if userName, groupName, err := deps.lookupServiceUserGroup(svc); err == nil {
			userName = strings.TrimSpace(userName)
			groupName = strings.TrimSpace(groupName)
			if userName == "" || userName == "root" {
				return TargetOwnership{Mode: 0o600, Chown: true, UID: 0, GID: 0}
			}

			var (
				gid    int
				gidErr error
			)
			if groupName != "" {
				if deps.lookupGroupID != nil {
					gid, gidErr = deps.lookupGroupID(groupName)
				} else {
					gidErr = errors.New("group lookup unavailable")
				}
			} else if deps.lookupUserPrimaryGID != nil {
				gid, gidErr = deps.lookupUserPrimaryGID(userName)
			} else {
				gidErr = errors.New("user lookup unavailable")
			}

			if gidErr == nil {
				return TargetOwnership{Mode: 0o640, Chown: true, UID: 0, GID: gid}
			}
		}
	}

	if deps.statOwner != nil {
		if uid, gid, ok := deps.statOwner(configPath); ok {
			if gid != 0 {
				return TargetOwnership{Mode: 0o640, Chown: true, UID: 0, GID: gid}
			}
			if uid != 0 && gid == 0 {
				return TargetOwnership{Mode: 0o600, Chown: true, UID: uid, GID: 0}
			}
		}
	}

	if deps.lookupGroupID != nil {
		if gid, err := deps.lookupGroupID("xray"); err == nil {
			return TargetOwnership{Mode: 0o640, Chown: true, UID: 0, GID: gid}
		}
	}

	slog.Warn("Unable to determine xray service user/group; tightening config to 0600",
		slog.String("service", svc),
		slog.String("config_path", configPath),
	)
	return TargetOwnership{Mode: 0o600}
}
