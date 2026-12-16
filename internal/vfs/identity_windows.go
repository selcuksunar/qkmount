//go:build windows

package vfs

// WinFsp maps the mounting Windows user through its own security layer. POSIX
// UID/GID values in FUSE metadata are placeholders on Windows.
func currentUID() uint32 { return 0 }
func currentGID() uint32 { return 0 }

