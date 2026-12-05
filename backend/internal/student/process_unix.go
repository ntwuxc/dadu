//go:build unix

package student

import (
	"os/exec"
	"syscall"
)

func startProcessTree(cmd *exec.Cmd) (kill, release func(), err error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	return func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }, func() {}, nil
}
