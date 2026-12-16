package backend

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"testing"

	"golang.org/x/crypto/ssh"
)

func testSSHPublicKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestSFTPHostKeyTrustOnFirstUseAndMismatch(t *testing.T) {
	opts := map[string]string{}
	b := &sftpBackend{options: opts}
	first := testSSHPublicKey(t)
	if err := b.verifyHostKey("example:22", nil, first); err != nil {
		t.Fatal(err)
	}
	pinned := opts["host_key_sha256"]
	if pinned == "" {
		t.Fatal("first host key was not pinned")
	}
	second := testSSHPublicKey(t)
	if err := b.verifyHostKey("example:22", nil, second); err == nil {
		t.Fatal("changed host key was accepted without approval")
	}
	if opts["host_key_sha256"] != pinned {
		t.Fatal("rejected key replaced the saved fingerprint")
	}
	opts["trust_new_host_key"] = "1"
	if err := b.verifyHostKey("example:22", nil, second); err != nil {
		t.Fatal(err)
	}
	if opts["host_key_sha256"] == pinned || opts["trust_new_host_key"] != "0" {
		t.Fatal("approved replacement was not pinned as a one-shot action")
	}
}

func TestSFTPConnectionErrorDetection(t *testing.T) {
	if !isSFTPConnectionError(io.EOF) {
		t.Fatal("EOF should invalidate an SFTP connection")
	}
	if !isSFTPConnectionError(errors.New("write: broken pipe")) {
		t.Fatal("broken pipe should invalidate an SFTP connection")
	}
	if isSFTPConnectionError(errors.New("permission denied")) {
		t.Fatal("permission errors must not trigger reconnects")
	}
}
