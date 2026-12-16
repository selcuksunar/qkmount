package backend

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

func init() {
	Register("sftp", func(name string, opts map[string]string) (Backend, error) {
		return newSFTP(name, opts)
	})
}

type sftpBackend struct {
	name       string
	addr       string
	user       string
	pass       string
	keyFile    string
	passphrase string
	base       string
	timeout    time.Duration
	options    map[string]string

	mu            sync.Mutex
	client        *ssh.Client
	sftp          *sftp.Client
	keepaliveStop chan struct{}
}

func newSFTP(name string, opts map[string]string) (*sftpBackend, error) {
	host := opts["host"]
	if host == "" {
		return nil, fmt.Errorf("sftp: host is required")
	}
	return &sftpBackend{
		name:       name,
		addr:       net.JoinHostPort(host, Opt(opts, "port", "22")),
		user:       Opt(opts, "user", "root"),
		pass:       opts["password"],
		keyFile:    opts["private_key"],
		passphrase: opts["passphrase"],
		base:       Clean(Opt(opts, "path", "/")),
		timeout:    25 * time.Second,
		options:    opts,
	}, nil
}

func (b *sftpBackend) Kind() string { return "sftp" }

func (b *sftpBackend) authMethods() ([]ssh.AuthMethod, error) {
	var methods []ssh.AuthMethod
	method := strings.ToLower(strings.TrimSpace(b.options["auth_method"]))
	keyFile := b.keyFile
	if method == "key" && strings.TrimSpace(keyFile) == "" {
		keyFile = "~/.ssh/id_ed25519"
	}

	// SSH agent remains available for legacy configurations that predate the
	// explicit password/private-key selector.
	if method == "" {
		if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
			if conn, err := net.Dial("unix", sock); err == nil {
				ag := agent.NewClient(conn)
				methods = append(methods, ssh.PublicKeysCallback(ag.Signers))
			}
		}
	}

	// Private key file.
	if keyFile != "" && method != "password" {
		path := expandHome(keyFile)
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("sftp: cannot read key %s: %w", path, err)
		}
		var signer ssh.Signer
		if b.passphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase(raw, []byte(b.passphrase))
		} else {
			signer, err = ssh.ParsePrivateKey(raw)
		}
		if err != nil {
			return nil, fmt.Errorf("sftp: cannot parse key: %w", err)
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}

	// Try conventional key names in ~/.ssh if nothing else was given.
	if method == "" && b.keyFile == "" && b.pass == "" {
		for _, name := range []string{"id_ed25519", "id_rsa", "id_ecdsa"} {
			p := expandHome("~/.ssh/" + name)
			if raw, err := os.ReadFile(p); err == nil {
				if signer, err := ssh.ParsePrivateKey(raw); err == nil {
					methods = append(methods, ssh.PublicKeys(signer))
				}
			}
		}
	}

	if b.pass != "" && method != "key" {
		methods = append(methods, ssh.Password(b.pass))
		methods = append(methods, ssh.KeyboardInteractive(
			func(user, instruction string, questions []string, echos []bool) ([]string, error) {
				answers := make([]string, len(questions))
				for i := range answers {
					answers[i] = b.pass
				}
				return answers, nil
			}))
	}
	if len(methods) == 0 {
		if method == "password" {
			return nil, fmt.Errorf("sftp: password authentication selected but password is empty")
		}
		if method == "key" {
			return nil, fmt.Errorf("sftp: private key authentication selected but no usable key was found")
		}
		return nil, fmt.Errorf("sftp: no authentication method configured (need password or key)")
	}
	return methods, nil
}

func (b *sftpBackend) connect() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.sftp != nil {
		return nil
	}
	methods, err := b.authMethods()
	if err != nil {
		return err
	}
	cfg := &ssh.ClientConfig{
		User: b.user,
		Auth: methods,
		HostKeyCallback: b.verifyHostKey,
		Timeout:         b.timeout,
	}
	dialer := net.Dialer{Timeout: b.timeout, KeepAlive: 30 * time.Second}
	raw, err := dialer.Dial("tcp", b.addr)
	if err != nil {
		return err
	}
	_ = raw.SetDeadline(time.Now().Add(b.timeout))
	clientConn, chans, reqs, err := ssh.NewClientConn(raw, b.addr, cfg)
	if err != nil {
		_ = raw.Close()
		return err
	}
	_ = raw.SetDeadline(time.Time{})
	conn := ssh.NewClient(clientConn, chans, reqs)
	sc, err := sftp.NewClient(conn,
		sftp.UseConcurrentReads(true),
		sftp.UseConcurrentWrites(true),
		sftp.MaxPacketUnchecked(32768))
	if err != nil {
		conn.Close()
		return err
	}
	b.client = conn
	b.sftp = sc
	b.keepaliveStop = make(chan struct{})
	go b.keepalive(conn, b.keepaliveStop)
	return nil
}

func (b *sftpBackend) Init() error { return b.connect() }

func (b *sftpBackend) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.closeLocked()
}

func (b *sftpBackend) closeLocked() error {
	if b.keepaliveStop != nil {
		close(b.keepaliveStop)
		b.keepaliveStop = nil
	}
	var firstErr error
	if b.sftp != nil {
		firstErr = b.sftp.Close()
		b.sftp = nil
	}
	if b.client != nil {
		if err := b.client.Close(); firstErr == nil {
			firstErr = err
		}
		b.client = nil
	}
	return firstErr
}

// verifyHostKey implements trust-on-first-use. The first successful key is
// persisted by childMount; a later mismatch is rejected unless the user armed
// the one-shot trust_new_host_key option in the connection editor.
func (b *sftpBackend) verifyHostKey(hostname string, remote net.Addr, key ssh.PublicKey) error {
	fingerprint := ssh.FingerprintSHA256(key)
	expected := strings.TrimSpace(b.options["host_key_sha256"])
	trustNew := optionEnabled(b.options["trust_new_host_key"])
	if expected == "" || trustNew {
		b.options["host_key_sha256"] = fingerprint
		b.options["trust_new_host_key"] = "0"
		return nil
	}
	if expected != fingerprint {
		return fmt.Errorf("sftp: server identity changed for %s (expected %s, received %s); verify the server, then enable 'Trust the server key on next connection'", hostname, expected, fingerprint)
	}
	return nil
}

func (b *sftpBackend) keepalive(conn *ssh.Client, stop <-chan struct{}) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	failures := 0
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			_, _, err := conn.SendRequest("keepalive@openssh.com", true, nil)
			if err == nil {
				failures = 0
				continue
			}
			failures++
			if failures >= 3 {
				b.invalidateClient(conn)
				return
			}
		}
	}
}

func (b *sftpBackend) invalidateClient(conn *ssh.Client) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.client == conn {
		_ = b.closeLocked()
	}
}

func (b *sftpBackend) invalidateSFTP(sc *sftp.Client) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.sftp == sc {
		_ = b.closeLocked()
	}
}

// c returns a live sftp client, reconnecting once if the connection died.
func (b *sftpBackend) c() (*sftp.Client, error) {
	b.mu.Lock()
	sc := b.sftp
	b.mu.Unlock()
	if sc != nil {
		return sc, nil
	}
	if err := b.connect(); err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.sftp, nil
}

func optionEnabled(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func isSFTPConnectionError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, fragment := range []string{
		"connection lost", "connection reset", "broken pipe", "closed network connection", "unexpected eof",
	} {
		if strings.Contains(msg, fragment) {
			return true
		}
	}
	return false
}

// withSFTPRead retries one idempotent operation after invalidating a dead SSH
// session. Mutating operations deliberately do not use this helper because a
// transport failure cannot prove whether the server already applied a write.
func withSFTPRead[T any](b *sftpBackend, fn func(*sftp.Client) (T, error)) (T, error) {
	var zero T
	sc, err := b.c()
	if err != nil {
		return zero, err
	}
	value, err := fn(sc)
	if !isSFTPConnectionError(err) {
		return value, err
	}
	b.invalidateSFTP(sc)
	sc, err = b.c()
	if err != nil {
		return zero, err
	}
	value, err = fn(sc)
	if isSFTPConnectionError(err) {
		b.invalidateSFTP(sc)
	}
	return value, err
}

func (b *sftpBackend) mutate(fn func(*sftp.Client) error) error {
	sc, err := b.c()
	if err != nil {
		return err
	}
	err = fn(sc)
	if isSFTPConnectionError(err) {
		b.invalidateSFTP(sc)
	}
	return err
}

func (b *sftpBackend) remote(p string) string {
	clean := Clean(p)
	if b.base == "/" || b.base == "" {
		return clean
	}
	if clean == "/" {
		return b.base
	}
	return path.Join(b.base, clean)
}

func (b *sftpBackend) Stat(p string) (*Attr, error) {
	fi, err := withSFTPRead(b, func(sc *sftp.Client) (os.FileInfo, error) {
		return sc.Stat(b.remote(p))
	})
	if err != nil {
		if os.IsNotExist(err) {
			return nil, os.ErrNotExist
		}
		if strings.Contains(err.Error(), "permission") {
			return nil, os.ErrPermission
		}
		return nil, err
	}
	return &Attr{
		IsDir: fi.IsDir(),
		Size:  fi.Size(),
		Mode:  uint32(fi.Mode().Perm()),
		Mtime: fi.ModTime(),
		Atime: fi.ModTime(),
		Ctime: fi.ModTime(),
	}, nil
}

func (b *sftpBackend) ReadDir(p string) ([]DirEntry, error) {
	entries, err := withSFTPRead(b, func(sc *sftp.Client) ([]os.FileInfo, error) {
		return sc.ReadDir(b.remote(p))
	})
	if err != nil {
		if os.IsNotExist(err) {
			return nil, os.ErrNotExist
		}
		return nil, err
	}
	out := make([]DirEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, DirEntry{
			Name:  e.Name(),
			IsDir: e.IsDir(),
			Size:  e.Size(),
			Mtime: e.ModTime(),
			Mode:  uint32(e.Mode().Perm()),
		})
	}
	SortEntries(out)
	return out, nil
}

func (b *sftpBackend) Mkdir(p string, mode uint32) error {
	return b.mutate(func(sc *sftp.Client) error { return sc.Mkdir(b.remote(p)) })
}
func (b *sftpBackend) Remove(p string) error {
	return b.mutate(func(sc *sftp.Client) error { return sc.Remove(b.remote(p)) })
}
func (b *sftpBackend) RemoveDir(p string) error {
	return b.mutate(func(sc *sftp.Client) error { return sc.RemoveDirectory(b.remote(p)) })
}
func (b *sftpBackend) Rename(o, n string) error {
	return b.mutate(func(sc *sftp.Client) error { return sc.Rename(b.remote(o), b.remote(n)) })
}
func (b *sftpBackend) Truncate(p string, size int64) error {
	return b.mutate(func(sc *sftp.Client) error { return sc.Truncate(b.remote(p), size) })
}
func (b *sftpBackend) Chmod(p string, mode uint32) error {
	return b.mutate(func(sc *sftp.Client) error { return sc.Chmod(b.remote(p), os.FileMode(mode&0o777)) })
}
func (b *sftpBackend) Chtimes(p string, a, m time.Time) error {
	return b.mutate(func(sc *sftp.Client) error { return sc.Chtimes(b.remote(p), a, m) })
}

func (b *sftpBackend) StatFS() (uint64, uint64, uint64) {
	s, err := withSFTPRead(b, func(sc *sftp.Client) (*sftp.StatVFS, error) {
		return sc.StatVFS(b.remote("/"))
	})
	if err != nil {
		return 1 << 40, 1 << 39, 1 << 39
	}
	total := s.TotalSpace()
	free := s.FreeSpace()
	return total, free, free
}

func (b *sftpBackend) OpenRead(p string) (ReadHandle, error) {
	type openedRead struct {
		file *sftp.File
		sc   *sftp.Client
		size int64
	}
	opened, err := withSFTPRead(b, func(sc *sftp.Client) (openedRead, error) {
		f, err := sc.Open(b.remote(p))
		if err != nil {
			return openedRead{}, err
		}
		fi, err := f.Stat()
		if err != nil {
			_ = f.Close()
			return openedRead{}, err
		}
		return openedRead{file: f, sc: sc, size: fi.Size()}, nil
	})
	if err != nil {
		if os.IsNotExist(err) {
			return nil, os.ErrNotExist
		}
		return nil, err
	}
	return &sftpRead{backend: b, client: opened.sc, f: opened.file, size: opened.size}, nil
}

func (b *sftpBackend) OpenWrite(p string, truncate bool) (WriteHandle, error) {
	return NewStagedWriter(p, func(fp string, r io.Reader, size int64) error {
		return b.mutate(func(sc *sftp.Client) error {
			remote := b.remote(fp)
			_ = sc.MkdirAll(path.Dir(remote))
			f, err := sc.OpenFile(remote, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(f, r)
			closeErr := f.Close()
			if copyErr != nil {
				return copyErr
			}
			return closeErr
		})
	}, nil)
}

type sftpRead struct {
	backend *sftpBackend
	client  *sftp.Client
	f       *sftp.File
	size    int64
}

func (h *sftpRead) ReadAt(p []byte, off int64) (int, error) {
	n, err := h.f.ReadAt(p, off)
	if isSFTPConnectionError(err) && !errors.Is(err, io.EOF) {
		h.backend.invalidateSFTP(h.client)
	}
	return n, err
}
func (h *sftpRead) Size() int64  { return h.size }
func (h *sftpRead) Close() error { return h.f.Close() }

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return path.Join(home, p[2:])
		}
	}
	return p
}
