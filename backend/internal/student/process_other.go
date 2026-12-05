//go:build !unix && !windows

package student

import "os/exec"

func startProcessTree(cmd *exec.Cmd) (kill, release func(), err error) {
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	return func() { _ = cmd.Process.Kill() }, func() {}, nil
}
