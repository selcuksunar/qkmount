//go:build windows

package mount

import "testing"

func TestNormalizeDrive(t *testing.T) {
	tests := []struct {
		input string
		want  string
		ok    bool
	}{
		{input: "z:", want: "Z:", ok: true},
		{input: `X:\`, want: "X:", ok: true},
		{input: " D: ", want: "D:", ok: true},
		{input: `C:\QKMount\drive`, ok: false},
		{input: "C:", ok: false},
		{input: "", ok: false},
	}
	for _, test := range tests {
		got, ok := normalizeDrive(test.input)
		if got != test.want || ok != test.ok {
			t.Errorf("normalizeDrive(%q) = %q, %v; want %q, %v", test.input, got, ok, test.want, test.ok)
		}
	}
}

func TestPrepareMountPointRejectsReservedDrive(t *testing.T) {
	if _, _, err := PrepareMountPoint("X:", []string{"X:"}); err == nil {
		t.Fatal("expected a duplicate drive assignment error")
	}
}

