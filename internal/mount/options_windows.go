//go:build windows

package mount

import "strings"

// MountOptions builds WinFsp-specific options. Linux-only fsname/subtype
// options are deliberately omitted because WinFsp exposes native volume names.
func MountOptions(name string, readOnly bool) []string {
	volumeName := strings.NewReplacer(",", "_", ":", "_").Replace(strings.TrimSpace(name))
	if volumeName == "" {
		volumeName = "QKMount"
	} else {
		volumeName = "QKMount - " + volumeName
	}
	opts := []string{"volname=" + volumeName, "FileSystemName=QKMount"}
	if readOnly {
		opts = append(opts, "ro")
	}
	return []string{"-o", strings.Join(opts, ",")}
}

