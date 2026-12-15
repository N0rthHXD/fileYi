package app

import (
	"fmt"
	"os/exec"
	"runtime"
)

func openFolder(path string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer", path)
	case "darwin":
		cmd = exec.Command("open", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%w", err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
