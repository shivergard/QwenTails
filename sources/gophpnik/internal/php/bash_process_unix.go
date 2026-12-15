//go:build linux || darwin || freebsd || openbsd || netbsd || dragonfly

package php

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func configureBashProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		// Kill the pipeline, not just its shell, on cancellation or output overflow.
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
