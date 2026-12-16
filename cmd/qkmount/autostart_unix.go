//go:build !windows

package main

import (
	"os"
	"path/filepath"
)

func autostartPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "autostart", "qkmount.desktop"), nil
}

func setAutostart(enable bool) error {
	path, err := autostartPath()
	if err != nil {
		return err
	}
	if !enable {
		err := os.Remove(path)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		self = "qkmount"
	}
	entry := "[Desktop Entry]\nType=Application\nName=QKMount\nComment=Mount cloud drives locally\n" +
		"Exec=" + self + " serve\nIcon=qkmount\nTerminal=false\nX-GNOME-Autostart-enabled=true\n"
	return os.WriteFile(path, []byte(entry), 0o644)
}

func autostartEnabled() (bool, error) {
	path, err := autostartPath()
	if err != nil {
		return false, err
	}
	_, err = os.Stat(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}
