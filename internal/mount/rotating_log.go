package mount

import (
	"fmt"
	"io"
	"os"
	"sync"
)

const (
	mountLogMaxBytes = 5 << 20
	mountLogBackups  = 3
)

// rotatingLog bounds noisy per-mount logs without an external dependency.
// The active file is path and older files are path.1 through path.backups.
type rotatingLog struct {
	mu      sync.Mutex
	path    string
	max     int64
	backups int
	file    *os.File
	size    int64
}

func newRotatingLog(path string, max int64, backups int) (*rotatingLog, error) {
	if max <= 0 {
		return nil, fmt.Errorf("log maximum must be positive")
	}
	r := &rotatingLog{path: path, max: max, backups: backups}
	if err := r.open(); err != nil {
		return nil, err
	}
	if r.size >= r.max {
		if err := r.rotate(); err != nil {
			if r.file != nil {
				_ = r.file.Close()
			}
			return nil, err
		}
	}
	return r, nil
}

func (r *rotatingLog) open() error {
	f, err := os.OpenFile(r.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	r.file = f
	r.size = info.Size()
	return nil
}

func (r *rotatingLog) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	total := 0
	for len(p) > 0 {
		if r.size >= r.max {
			if err := r.rotate(); err != nil {
				return total, err
			}
		}
		room := int(r.max - r.size)
		if room > len(p) {
			room = len(p)
		}
		n, err := r.file.Write(p[:room])
		total += n
		r.size += int64(n)
		p = p[n:]
		if err != nil {
			return total, err
		}
		if n == 0 {
			return total, io.ErrShortWrite
		}
	}
	return total, nil
}

func (r *rotatingLog) rotate() error {
	if r.file != nil {
		if err := r.file.Close(); err != nil {
			return err
		}
		r.file = nil
	}
	if r.backups > 0 {
		if err := removeIfPresent(fmt.Sprintf("%s.%d", r.path, r.backups)); err != nil {
			return err
		}
		for i := r.backups - 1; i >= 1; i-- {
			if err := renameIfPresent(fmt.Sprintf("%s.%d", r.path, i), fmt.Sprintf("%s.%d", r.path, i+1)); err != nil {
				return err
			}
		}
		if err := renameIfPresent(r.path, r.path+".1"); err != nil {
			return err
		}
	} else {
		if err := removeIfPresent(r.path); err != nil {
			return err
		}
	}
	r.size = 0
	return r.open()
}

func removeIfPresent(path string) error {
	err := os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func renameIfPresent(oldPath, newPath string) error {
	err := os.Rename(oldPath, newPath)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func (r *rotatingLog) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.file == nil {
		return nil
	}
	err := r.file.Close()
	r.file = nil
	return err
}
