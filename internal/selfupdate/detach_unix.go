//go:build !windows

package selfupdate

import (
	"os/exec"
	"syscall"
)

// detach starts the child in its own session, so it outlives the parent and
// does not receive the terminal's signals (Ctrl-C on the parent command).
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
