package student

import (
	"os/exec"
	"sync"
)

type process struct {
	cmd     *exec.Cmd
	kill    func()
	done    chan struct{}
	stopped sync.Once
	err     error
}

func startProcess(cmd *exec.Cmd) (*process, error) {
	kill, release, err := startProcessTree(cmd)
	if err != nil {
		return nil, err
	}
	p := &process{cmd: cmd, kill: kill, done: make(chan struct{})}
	go func() {
		p.err = cmd.Wait()
		p.stop()
		release()
		close(p.done)
	}()
	return p, nil
}

func (p *process) stop() {
	p.stopped.Do(p.kill)
}
