//go:build !windows

package mount

import (
	"os"
	"strings"
)

// MountOptions builds the FUSE option list for Linux and macOS.
func MountOptions(name string, readOnly bool) []string {
	fsname := "QKMount:" + strings.NewReplacer(" ", "_", ",", "_", ":", "_").Replace(name)
	opts := []string{"fsname=" + fsname, "subtype=qkmount"}
	if readOnly {
		opts = append(opts, "ro")
	}
	return []string{"-o", strings.Join(opts, ",")}
}

// PrepareMountPoint leaves Unix directory mount points unchanged.
func PrepareMountPoint(path string, reserved []string) (string, bool, error) {
	return path, false, nil
}

// EnsureMountPoint creates the Unix directory that will receive the mount.
func EnsureMountPoint(path string) error { return os.MkdirAll(path, 0o755) }

