//go:build !windows

package main

import (
	"os"
	"os/exec"
)

func setHideWindow(cmd *exec.Cmd) {}

func moveToTrash(path string) error {
	return os.Remove(path)
}

func revealInExplorer(path string) {}
