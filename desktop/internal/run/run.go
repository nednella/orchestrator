// Package run is how the services call other programs: gh, git and shell commands.
package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/nednella/orchestrator/internal/environ"
)

const (
	// GHTimeout bounds a call to gh.
	GHTimeout = 20 * time.Second

	// outputCap bounds what a command may print before the rest is dropped.
	outputCap = 4 << 20
	// waitDelay is how long a cancelled command's output pipes may stay open.
	waitDelay = 5 * time.Second
)

// Runner runs a command in dir and returns its stdout. Services take one as an
// argument so tests never reach GitHub.
type Runner func(ctx context.Context, dir, name string, args ...string) ([]byte, error)

// EnvRunner is a Runner that also sets the command's environment (nil keeps ours).
type EnvRunner func(ctx context.Context, dir string, env []string, name string, args ...string) ([]byte, error)

type envKey struct{}

// WithEnv is ctx for a command that gets the entries of env in its environment, in place of any of the same name.
func WithEnv(ctx context.Context, env ...string) context.Context {
	return context.WithValue(ctx, envKey{}, env)
}

// AddedEnv is what WithEnv adds to the environment of a command run with ctx.
func AddedEnv(ctx context.Context) []string {
	env, _ := ctx.Value(envKey{}).([]string)
	return env
}

// Exec is the Runner that runs the real command.
func Exec(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	return ExecEnv(ctx, dir, nil, name, args...)
}

// ExecEnv is the EnvRunner that runs the real command. The command and what it starts
// share a process group, and the whole group is killed when ctx ends.
// It leaves out what would point git at another repo (commandEnv).
func ExecEnv(ctx context.Context, dir string, env []string, name string, args ...string) ([]byte, error) {
	if name == "" {
		return nil, errors.New("running a command: no command given")
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir, cmd.Env = dir, commandEnv(ctx, env)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = waitDelay
	stdout, stderr := &capped{max: outputCap}, &capped{max: outputCap}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := cmd.Start()
	if err == nil {
		running.add(cmd.Process.Pid)
		err = cmd.Wait()
		running.remove(cmd.Process.Pid)
	}
	if err != nil {
		msg, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n")
		return nil, fmt.Errorf("%s %s: %w: %s", name, strings.Join(args[:min(len(args), 1)], ""), err, msg)
	}
	return stdout.Bytes(), nil
}

// commandEnv is env, ours when it is nil, without GIT_DIR and its kin. An app started by a git hook, or a test run
// under git rebase --exec, has them, and they would point the git it runs in dir at that repo instead of dir's. What
// WithEnv put in ctx comes on top.
func commandEnv(ctx context.Context, env []string) []string {
	if env == nil {
		env = os.Environ()
	}
	return environ.With(environ.Without(env, environ.GitRepo...), AddedEnv(ctx)...)
}

// groups are the process groups of commands that are running, each named by its leader's pid.
type groups struct {
	mu   sync.Mutex
	pids map[int]bool
}

var running = groups{pids: map[int]bool{}}

func (g *groups) add(pid int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pids[pid] = true
}

func (g *groups) remove(pid int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.pids, pid)
}

// StopAll kills every command that is still running, with all it started, before the app exits. Each command
// runs in a process group of its own, and the timeout that would end it lives in the app, so without this it
// would outlive the app.
func StopAll() {
	running.mu.Lock()
	defer running.mu.Unlock()
	for pid := range running.pids {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
}

// capped keeps the first max bytes written and drops the rest.
type capped struct {
	buf bytes.Buffer // not embedded: its ReadFrom would let io.Copy bypass the cap
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

func (c *capped) Bytes() []byte  { return c.buf.Bytes() }
func (c *capped) String() string { return c.buf.String() }
