//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

const autostartRegistryPath = `Software\Microsoft\Windows\CurrentVersion\Run`
const autostartValueName = "QKMount"

func autostartCommand() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	launcher := filepath.Join(filepath.Dir(self), "qkmount-launcher.exe")
	if _, err := os.Stat(launcher); err == nil {
		return fmt.Sprintf(`"%s"`, launcher), nil
	}
	return fmt.Sprintf(`"%s" start`, self), nil
}

func setAutostart(enable bool) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, autostartRegistryPath, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if !enable {
		err := key.DeleteValue(autostartValueName)
		if err == registry.ErrNotExist {
			return nil
		}
		return err
	}
	command, err := autostartCommand()
	if err != nil {
		return err
	}
	return key.SetStringValue(autostartValueName, command)
}

func autostartEnabled() (bool, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, autostartRegistryPath, registry.QUERY_VALUE)
	if err == registry.ErrNotExist {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer key.Close()
	_, _, err = key.GetStringValue(autostartValueName)
	if err == registry.ErrNotExist {
		return false, nil
	}
	return err == nil, err
}
