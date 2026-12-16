//go:build windows

// Command qkmount-launcher starts QKMount without showing a console window.
package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func main() {
	self, err := os.Executable()
	if err != nil {
		return
	}
	qkmount := filepath.Join(filepath.Dir(self), "qkmount.exe")
	args := os.Args[1:]
	if len(args) == 0 {
		args = []string{"start"}
	}
	cmd := exec.Command(qkmount, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000, // CREATE_NO_WINDOW
	}
	_ = cmd.Start()
}
