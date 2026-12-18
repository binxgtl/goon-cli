//go:build !windows

package main

import (
	"errors"
	"os/exec"
	"runtime"
)

func openApp(url string) error {
	if runtime.GOOS == "darwin" {
		return launch(exec.Command("open", url))
	}
	return launch(exec.Command("xdg-open", url))
}
func chooseFolder() (string, error) {
	return "", errors.New("Nhập đường dẫn thư mục trên máy này.")
}
func showFailure(s string)       { logFailure(s) }
func prepareChild(cmd *exec.Cmd) {}

func localDrive(_ string) bool { return true }
