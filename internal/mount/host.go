// Package mount serves a backend as a real mounted filesystem and supervises
// the lifetime of those mounts.
package mount

import (
	"fmt"

	"github.com/winfsp/cgofuse/fuse"

	"qkmount/internal/backend"
	"qkmount/internal/vfs"
)

// Serve blocks, serving the backend at conn.MountPoint until it is unmounted.
// The caller must have already opened the backend with Init.
func Serve(be backend.Backend, name, mountpoint string, readOnly bool) error {
	fs := vfs.New(be, name, readOnly)
	host := fuse.NewFileSystemHost(fs)
	host.SetCapReaddirPlus(true)
	opts := MountOptions(name, readOnly)
	if !host.Mount(mountpoint, opts) {
		return fmt.Errorf("failed to mount %s at %s", name, mountpoint)
	}
	return nil
}

