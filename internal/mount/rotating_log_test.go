package mount

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRotatingLogBoundsFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mount.log")
	log, err := newRotatingLog(path, 8, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := log.Write([]byte("abcdefghijklmnopqrst")); err != nil {
		t.Fatal(err)
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{path, path + ".1", path + ".2"} {
		info, err := os.Stat(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if info.Size() > 8 {
			t.Fatalf("%s grew to %d bytes", name, info.Size())
		}
	}
	current, _ := os.ReadFile(path)
	if !strings.Contains(string(current), "qrst") {
		t.Fatalf("active log = %q", current)
	}
}
