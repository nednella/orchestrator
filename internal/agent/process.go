package agent

import (
	"bytes"
	"context"
	"io"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Process is a running agent, in a process group of its own.
type Process struct {
	Stdin  io.Writer
	Stdout io.Reader

	cmd    *exec.Cmd
	stderr *headBuffer
	said   *hider
	waited chan struct{}
}

// WithoutFlag is argv without flag and the value that follows it.
func WithoutFlag(argv []string, flag string) []string {
	i := slices.Index(argv, flag)
	if i < 0 {
		return argv
	}
	return slices.Concat(argv[:i], argv[min(i+2, len(argv)):])
}

// StartProcess starts s.Argv, which the end of ctx stops. What it writes on stderr goes to the echo, without s.Secret.
func StartProcess(ctx context.Context, s Start) (*Process, error) {
	p := &Process{cmd: exec.Command(s.Argv[0], s.Argv[1:]...), stderr: &headBuffer{max: 4096}, waited: make(chan struct{})}
	p.cmd.Dir = s.Dir
	p.cmd.Env = s.Env
	p.said = &hider{to: io.MultiWriter(s.Echo, p.stderr), start: s}
	p.cmd.Stderr = p.said
	p.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	p.cmd.WaitDelay = s.StopGrace
	var err error
	if p.Stdin, err = p.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	if p.Stdout, err = p.cmd.StdoutPipe(); err != nil {
		return nil, err
	}
	if err := p.cmd.Start(); err != nil {
		return nil, err
	}
	go stopOnCancel(ctx, p.cmd.Process.Pid, p.waited, s.StopGrace)
	return p, nil
}

// Wait waits for the process to exit, once its stdout has been read to its end.
func (p *Process) Wait() error {
	err := p.cmd.Wait()
	p.said.end()
	close(p.waited)
	return err
}

// Failed reports whether the process, which has exited, did so with an error.
func (p *Process) Failed() bool { return !p.cmd.ProcessState.Success() }

// Stderr is the start of what the process wrote on stderr, once it has exited.
func (p *Process) Stderr() string { return p.stderr.buf.String() }

// Hide is text without the secret.
func (s Start) Hide(text string) string {
	if s.Secret == "" {
		return text
	}
	return strings.ReplaceAll(text, s.Secret, "…")
}

// hider passes what is written to it on without the secret of start, which may come in more than one write.
type hider struct {
	to    io.Writer
	start Start
	// held is the end of what was written so far when the secret may begin there.
	held string
}

func (h *hider) Write(p []byte) (int, error) {
	text := h.start.Hide(h.held + string(p))
	held := max(len(h.start.Secret)-1, 0)
	for !strings.HasSuffix(text, h.start.Secret[:held]) {
		held--
	}
	h.held = text[len(text)-held:]
	if _, err := io.WriteString(h.to, text[:len(text)-held]); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (h *hider) end() { io.WriteString(h.to, h.held) }

// headBuffer keeps the first max bytes written to it.
type headBuffer struct {
	buf bytes.Buffer
	max int
}

func (b *headBuffer) Write(p []byte) (int, error) {
	if room := b.max - b.buf.Len(); room > 0 {
		b.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

// stopOnCancel stops the agent's whole process group when ctx ends: SIGTERM, then SIGKILL after the grace. The group takes in a process the agent started that still holds its stdout, which would keep its reader reading.
func stopOnCancel(ctx context.Context, pid int, waited <-chan struct{}, grace time.Duration) {
	select {
	case <-ctx.Done():
	case <-waited:
		return
	}
	syscall.Kill(-pid, syscall.SIGTERM)
	select {
	case <-waited:
	case <-time.After(grace):
		syscall.Kill(-pid, syscall.SIGKILL)
	}
}
