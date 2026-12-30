//go:build !darwin || !cgo

package ax

import (
	"fmt"
	"io"
	"os/exec"
)

type helperProc interface {
	Stdin() io.WriteCloser
	Stdout() io.ReadCloser
	Wait() error
	Kill() error
}

type execHelperProc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
}

func (p *execHelperProc) Stdin() io.WriteCloser { return p.stdin }
func (p *execHelperProc) Stdout() io.ReadCloser { return p.stdout }
func (p *execHelperProc) Wait() error           { return p.cmd.Wait() }
func (p *execHelperProc) Kill() error {
	if p.cmd != nil && p.cmd.Process != nil {
		return p.cmd.Process.Kill()
	}
	return nil
}

func startHelperProcess(binPath string, args ...string) (helperProc, error) {
	cmd := exec.Command(binPath, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("ax helper stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("ax helper stdout pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, fmt.Errorf("start ax helper (%s): %w", binPath, err)
	}
	return &execHelperProc{cmd: cmd, stdin: stdin, stdout: stdout}, nil
}
