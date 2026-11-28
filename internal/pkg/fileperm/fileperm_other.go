//go:build !linux

package fileperm

var platformChown func(string, int, int) error

// ResolveXrayConfigTarget returns strict 0600 permissions without chown on non-Linux hosts.
func ResolveXrayConfigTarget(_, _ string) TargetOwnership {
	return TargetOwnership{Mode: 0o600}
}
