//go:build windows

package mount

import (
	"fmt"
	"strings"
	"syscall"
)

var (
	kernel32Mount        = syscall.NewLazyDLL("kernel32.dll")
	procGetLogicalDrives = kernel32Mount.NewProc("GetLogicalDrives")
)

// IsMounted reports whether path looks like an active mount point.  WinFsp
// mounts appear either as a drive letter (X:\) or a reparse-point directory.
func IsMounted(path string) bool {
	drive, ok := normalizeDrive(path)
	if !ok {
		return false
	}
	mask, _, _ := procGetLogicalDrives.Call()
	bit := uintptr(1) << (drive[0] - 'A')
	return mask&bit != 0
}

// ForceUnmount is a no-op on Windows: terminating the FUSE host process
// detaches the WinFsp volume.
func ForceUnmount(path string) error { return nil }

// PrepareMountPoint converts old Unix-style directory mount points to a native
// Windows drive letter. Explicit values such as X: and X:\ are preserved and
// normalized; otherwise the highest available letter from Z: down to D: is
// selected and persisted by the manager.
func PrepareMountPoint(path string, reserved []string) (string, bool, error) {
	reservedDrives := make(map[string]bool, len(reserved))
	for _, value := range reserved {
		if drive, ok := normalizeDrive(value); ok {
			reservedDrives[drive] = true
		}
	}
	if drive, ok := normalizeDrive(path); ok {
		if reservedDrives[drive] {
			return "", false, fmt.Errorf("Windows drive %s is assigned to another connection", drive)
		}
		return drive, drive != path, nil
	}
	mask, _, callErr := procGetLogicalDrives.Call()
	if mask == 0 && callErr != syscall.Errno(0) {
		return "", false, fmt.Errorf("enumerate Windows drives: %w", callErr)
	}
	for letter := byte('Z'); letter >= 'D'; letter-- {
		bit := uintptr(1) << (letter - 'A')
		drive := string([]byte{letter, ':'})
		if mask&bit == 0 && !reservedDrives[drive] {
			return drive, true, nil
		}
	}
	return "", false, fmt.Errorf("no free Windows drive letter is available")
}

// EnsureMountPoint is intentionally a no-op for a drive-letter mount. WinFsp
// creates the volume; attempting os.MkdirAll("X:") would address the current
// directory on X: and can prevent the mount from starting.
func EnsureMountPoint(path string) error {
	if _, ok := normalizeDrive(path); !ok {
		return fmt.Errorf("Windows mount point must be a drive letter such as X:")
	}
	return nil
}

func normalizeDrive(path string) (string, bool) {
	path = strings.TrimSpace(strings.ReplaceAll(path, "/", `\`))
	path = strings.TrimSuffix(path, `\`)
	if len(path) != 2 || path[1] != ':' {
		return "", false
	}
	letter := path[0]
	if letter >= 'a' && letter <= 'z' {
		letter -= 'a' - 'A'
	}
	if letter < 'D' || letter > 'Z' {
		return "", false
	}
	return string([]byte{letter, ':'}), true
}

// DefaultMountRoot returns a sensible base directory for mounts.
func DefaultMountRoot() string {
	return ""
}

