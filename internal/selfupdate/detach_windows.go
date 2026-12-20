//go:build windows

package selfupdate

import "os/exec"

func detach(cmd *exec.Cmd) {}
