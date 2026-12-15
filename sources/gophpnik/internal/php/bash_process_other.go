//go:build !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package php

import "os/exec"

// Other platforms use CommandContext's direct-process cancellation.
func configureBashProcess(cmd *exec.Cmd) {}
