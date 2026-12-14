package infra

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

// StartDesktopAppAgain starts a new copy of the running program in its own session.
func (desktopAppClient *DesktopAppClient) StartDesktopAppAgain(restartSettingName string) error {
	executablePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("find the running program: %w", err)
	}

	restartCommand := exec.Command(executablePath)
	restartCommand.Env = append(os.Environ(), restartSettingName+"=true")
	restartCommand.SysProcAttr = &syscall.SysProcAttr{Setsid: true}

	if err := restartCommand.Start(); err != nil {
		return fmt.Errorf("start %s again: %w", executablePath, err)
	}

	return restartCommand.Process.Release()
}
