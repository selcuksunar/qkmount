// Package mount serves a backend as a real mounted filesystem and supervises
// the lifetime of those mounts.
package mount

import (
	"fmt"
	"time"

	"github.com/winfsp/cgofuse/fuse"

	"qkmount/internal/backend"
	"qkmount/internal/vfs"
)

// Serve blocks, serving the backend at conn.MountPoint until it is unmounted.
// The caller must have already opened the backend with Init.
func Serve(be backend.Backend, name, mountpoint string, readOnly bool) error {
	return ServeControlled(be, name, mountpoint, readOnly, nil)
}

// ServeControlled is Serve with an optional graceful-stop signal. The stop
// channel is used by the supervisor child protocol so FileSystemHost.Unmount
// gets a chance to flush and close open handles before the process exits.
func ServeControlled(be backend.Backend, name, mountpoint string, readOnly bool, stop <-chan struct{}) error {
	fs := vfs.New(be, name, readOnly)
	host := fuse.NewFileSystemHost(fs)
	host.SetCapReaddirPlus(true)
	opts := MountOptions(name, readOnly)
	done := make(chan struct{})
	defer close(done)
	if stop != nil {
		go func() {
			select {
			case <-stop:
				// Unmount is only available after FUSE Init. A stop can race
				// startup, so retry briefly until the host becomes ready.
				for i := 0; i < 50; i++ {
					if host.Unmount() {
						return
					}
					select {
					case <-done:
						return
					case <-time.After(100 * time.Millisecond):
					}
				}
			case <-done:
			}
		}()
	}
	if !host.Mount(mountpoint, opts) {
		return fmt.Errorf("failed to mount %s at %s", name, mountpoint)
	}
	return nil
}
