package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const runKey = "Software\\Microsoft\\Windows\\CurrentVersion\\Run"
const runName = "GRID Worker"

func startupPath() string {
	exe, e := os.Executable()
	if e != nil {
		return ""
	}
	return "\"" + filepath.Join(filepath.Dir(exe), "grid-desktop.exe") + "\""
}
func platformChecks(ctx context.Context) (bool, *bool) {
	var wsl bool
	if system, e := windows.GetSystemDirectory(); e == nil {
		cmd := exec.CommandContext(ctx, filepath.Join(system, "wsl.exe"), "--status")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		wsl = cmd.Run() == nil
	}
	key, e := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if e != nil && e != registry.ErrNotExist {
		return wsl, nil
	}
	enabled := false
	if e == nil {
		defer key.Close()
		value, _, e := key.GetStringValue(runName)
		if e == nil && value == startupPath() {
			enabled = true
		} else if e != registry.ErrNotExist {
			return wsl, nil
		}
	}
	return wsl, &enabled
}
func platformChange(action string) error {
	failure := errors.New("Windows could not apply this choice. Check your user permissions and installation.")
	switch action {
	case "setup-login", "setup-unlogin":
		path := startupPath()
		if path == "" {
			return failure
		}
		if _, err := os.Stat(path[1 : len(path)-1]); err != nil {
			return failure
		}
		key, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE|registry.SET_VALUE)
		if err != nil {
			return failure
		}
		defer key.Close()
		old, _, e := key.GetStringValue(runName)
		if e != registry.ErrNotExist && (e != nil || old != path) {
			return failure
		}
		if action == "setup-login" {
			err = key.SetStringValue(runName, path)
		} else if e == nil {
			err = key.DeleteValue(runName)
		}
		if err != nil {
			return failure
		}
	case "setup-docker", "setup-wsl":
		url := "https://docs.docker.com/desktop/setup/install/windows-install/"
		if action == "setup-wsl" {
			url = "ms-windows-store://pdp/?ProductId=9P9TQF7MRM4R"
		}
		dir, err := windows.GetWindowsDirectory()
		if err != nil {
			return failure
		}
		cmd := exec.Command(filepath.Join(dir, "explorer.exe"), url)
		if cmd.Start() != nil {
			return failure
		}
		go cmd.Wait()
	default:
		return failure
	}
	return nil
}
