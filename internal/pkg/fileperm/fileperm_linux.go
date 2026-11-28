//go:build linux

package fileperm

import (
	"context"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"syscall"
	"time"
)

var platformChown = os.Chown

// ResolveXrayConfigTarget resolves the least-privilege mode and ownership for Xray config.json on Linux.
func ResolveXrayConfigTarget(configPath, serviceName string) TargetOwnership {
	return resolveLinuxTarget(configPath, serviceName, linuxResolverDeps{
		geteuid:                os.Geteuid,
		lookupServiceUserGroup: lookupSystemdUserGroup,
		lookupGroupID:          lookupOSGroupID,
		lookupUserPrimaryGID:   lookupOSUserPrimaryGID,
		statOwner:              statFileOwner,
	})
}

func lookupSystemdUserGroup(serviceName string) (string, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	out, err := exec.CommandContext(ctx, "systemctl", "show", "-p", "User", "-p", "Group", serviceName).Output()
	if err != nil {
		return "", "", err
	}

	userName, groupName := parseSystemdUserGroupOutput(string(out))
	return userName, groupName, nil
}

func lookupOSGroupID(groupName string) (int, error) {
	grp, err := user.LookupGroup(groupName)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(grp.Gid)
}

func lookupOSUserPrimaryGID(username string) (int, error) {
	usr, err := user.Lookup(username)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(usr.Gid)
}

func statFileOwner(path string) (int, int, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, 0, false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st == nil {
		return 0, 0, false
	}
	return int(st.Uid), int(st.Gid), true
}
