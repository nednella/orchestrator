package term

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nednella/orchestrator/internal/environ"
	"github.com/nednella/orchestrator/internal/thread"
)

const (
	titleOption    = "@orchestrator-name"
	issueOption    = "@orchestrator-issue"
	modelOption    = "@orchestrator-model"
	providerOption = "@orchestrator-provider"
	effortOption   = "@orchestrator-effort"
	fastOption     = "@orchestrator-fast"
	accessOption   = "@orchestrator-access"
	actionOption   = "@orchestrator-action"
	forkOption     = "@orchestrator-fork"
	branchOption   = "@orchestrator-branch"
	parentOption   = "@orchestrator-parent"
	setupOption    = "@orchestrator-setup"
	sideOption     = "@orchestrator-side"
	grantOption    = "@orchestrator-grant"
)

const conf = `
set -g status off
set -g prefix None
unbind C-b
set -g default-terminal tmux-256color
set -sa terminal-features ',*:RGB:extkeys'
set -s escape-time 0
set -g focus-events on
set -g mouse on
set -s extended-keys always
set -s extended-keys-format csi-u
set -g allow-passthrough on
set -g set-clipboard on
set -g history-limit 50000
`

// Tmux drives the private tmux server that keeps agents alive while orchestrator is closed.
type Tmux struct {
	socket string
	conf   string
	env    []string // the environment tmux and its sessions start with; the process's when nil
}

// NewTmux prepares the config file in dir. socket names the private server.
func NewTmux(socket, dir string) (*Tmux, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("creating state dir: %w", err)
	}
	path := filepath.Join(dir, "tmux.conf")
	if err := os.WriteFile(path, []byte(conf), 0o600); err != nil {
		return nil, fmt.Errorf("writing tmux config: %w", err)
	}
	return &Tmux{socket: socket, conf: path}, nil
}

// WithEnv is t with env, in place of the process's environment, as the environment of the tmux server and of the
// processes that attach to it.
func (t *Tmux) WithEnv(env []string) *Tmux {
	with := *t
	with.env = env
	return &with
}

// Info is one agent session as tmux reports it.
type Info struct {
	Name     thread.Name
	Title    string
	Path     string
	Issue    string // the GitHub issue number the session was started for, or ""
	Provider string // the agent the session runs, "" for one started before orchestrator kept it
	Model    string // the model the agent runs: the start choice until its first turn, then what it used last, or ""
	Effort   string // the effort the agent runs, kept like Model, or ""
	Fast     bool   // the agent runs in its faster mode
	Access   thread.Access
	Action   string // the queue action the session was started with, or ""
	Fork     string // the session a fork was forked from, or ""
	Branch   string // the branch the thread works on, in the worktree it started in, or ""
	Parent   string // the thread that delegated to this one, or ""
	Side     bool   // the session is a side chat of the thread Fork names
	// Grant is set only for an orchestrator, which runs Read itself: the most access a thread it starts, wakes or
	// messages may have.
	Grant   thread.Access
	Created time.Time
	PID     int // the process the session's pane runs: the agent, or the shell that started it
}

// Shell is one shell session as tmux reports it.
type Shell struct {
	Name    thread.Name
	Folder  string // the folder the shell started in; only ListAll reads it
	Command string // the name of the process in front in the shell's pane, such as zsh, vim or node, or ""
	PID     int    // the shell's own process, which its pane runs
	Path    string // the folder the shell is in now; only ShellPaths reads it
	Setup   string // the thread whose set-up command the shell runs, "" for any other shell; only ListAll reads it
}

// argv runs tmux with -u: without a UTF-8 locale (an app started from Finder has none)
// tmux turns the tabs in list output into \011 and draws non-ASCII text as underscores.
func (t *Tmux) argv(args ...string) []string {
	return append([]string{"tmux", "-u", "-L", t.socket, "-f", t.conf}, args...)
}

func (t *Tmux) run(ctx context.Context, args ...string) (string, error) {
	return t.runWith(ctx, t.cleanEnv(), args...)
}

// runWith is run with env as the environment of the tmux client.
func (t *Tmux) runWith(ctx context.Context, env []string, args ...string) (string, error) {
	argv := t.argv(args...)
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return stdout.String(), fmt.Errorf("tmux %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// inherited are dropped from the environment the tmux server starts with: TMUX so an app started
// inside another tmux can still attach, a thread's identity so an app or test started inside
// an orchestrator thread does not pass it on to every thread and shell it starts, and GIT_DIR and its kin so an app
// started by a git hook does not point the git of every thread and shell at that repo.
var inherited = slices.Concat([]string{"TMUX", "ORCHESTRATOR_THREAD", "ORCHESTRATOR_CONTROL", "ORCHESTRATOR_PROJECT"}, environ.GitRepo)

func (t *Tmux) cleanEnv() []string {
	env := os.Environ()
	if t.env != nil {
		env = t.env
	}
	return environ.Without(env, inherited...)
}

// ListAll returns the agent sessions and the shell sessions.
// No running server means no sessions; any other failure is an error, because
// callers must not read it as "everything ended".
//
// Under load tmux has printed a session's line cut short, with its newline and the other lines whole. A list with
// such a line is read again, and is an error when it stays so: dropping the line would end the thread it names.
func (t *Tmux) ListAll(ctx context.Context) ([]Info, []Shell, error) {
	const tries = 3
	for try := 1; ; try++ {
		infos, shells, short, err := t.listOnce(ctx)
		if !short {
			return infos, shells, err
		}
		if try == tries {
			return nil, nil, errors.New("tmux list-sessions printed a session cut short")
		}
	}
}

// listOnce is one list-sessions, and whether one of its lines was cut short.
func (t *Tmux) listOnce(ctx context.Context) (infos []Info, shells []Shell, short bool, err error) {
	const fields = 19
	// The process name comes last, so a tab in it stays in its own field.
	out, err := t.run(ctx, "list-sessions", "-F", "#{session_name}\t#{"+titleOption+"}\t#{session_path}\t#{"+issueOption+"}\t#{"+modelOption+"}\t#{"+effortOption+"}\t#{"+accessOption+"}\t#{"+actionOption+"}\t#{"+forkOption+"}\t#{session_created}\t#{pane_pid}\t#{"+branchOption+"}\t#{"+parentOption+"}\t#{"+sideOption+"}\t#{"+fastOption+"}\t#{"+setupOption+"}\t#{"+grantOption+"}\t#{"+providerOption+"}\t#{pane_current_command}")
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && noServer(err.Error()) {
			return nil, nil, false, nil
		}
		return nil, nil, false, err
	}
	for line := range strings.SplitSeq(out, "\n") {
		f := strings.SplitN(line, "\t", fields)
		if len(f) != fields {
			if line != "" {
				return nil, nil, true, nil
			}
			continue
		}
		name, err := thread.ParseName(f[0])
		if err != nil {
			continue
		}
		if name.IsShell() {
			pid, _ := strconv.Atoi(f[10])
			shells = append(shells, Shell{Name: name, Folder: f[2], Command: f[18], PID: pid, Setup: f[15]})
			continue
		}
		// Every thread of this build has an access tag; a session with none is not one of its threads.
		if f[6] == "" {
			continue
		}
		info := Info{Name: name, Title: f[1], Path: f[2], Issue: f[3], Model: f[4], Effort: f[5], Access: thread.StoredAccess(f[6]), Action: f[7], Fork: f[8], Branch: f[11], Parent: f[12], Side: f[13] == "1", Fast: f[14] == "1", Grant: thread.StoredGrant(f[16]), Provider: f[17]}
		if secs, err := strconv.ParseInt(f[9], 10, 64); err == nil {
			info.Created = time.Unix(secs, 0)
		}
		info.PID, _ = strconv.Atoi(f[10])
		infos = append(infos, info)
	}
	return infos, shells, false, nil
}

// ShellPaths are the shell sessions with the folder each is in now: a shell's folder
// follows its cd, so it is the pane's current folder, not the one the session started in. No running server means no
// shells.
func (t *Tmux) ShellPaths(ctx context.Context) ([]Shell, error) {
	out, err := t.run(ctx, "list-panes", "-a", "-F", "#{session_name}\t#{pane_current_path}")
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && noServer(err.Error()) {
			return nil, nil
		}
		return nil, err
	}
	var shells []Shell
	for line := range strings.SplitSeq(out, "\n") {
		// The folder comes last, so a tab in it stays in its own field.
		f := strings.SplitN(line, "\t", 2)
		if len(f) != 2 {
			continue
		}
		if name, err := thread.ParseName(f[0]); err == nil && name.IsShell() {
			shells = append(shells, Shell{Name: name, Path: f[1]})
		}
	}
	return shells, nil
}

// ServerPID is the tmux server's process, or 0 when no server runs.
func (t *Tmux) ServerPID(ctx context.Context) (int, error) {
	out, err := t.run(ctx, "display-message", "-p", "#{pid}")
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && noServer(err.Error()) {
			return 0, nil
		}
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(out))
}

// noServer recognises tmux's message for a socket nobody listens on.
func noServer(msg string) bool {
	return strings.Contains(msg, "no server running") ||
		strings.Contains(msg, "error connecting") && (strings.Contains(msg, "No such file") || strings.Contains(msg, "Connection refused"))
}

// target names a session for -t. The "=" makes tmux match the whole name: without
// it "p/1" also matches "p/10". The ":" lets commands that take a pane accept it.
func target(name thread.Name) string { return "=" + name.String() + ":" }

// arg escapes a trailing ";", which tmux would take as the end of the command.
func arg(s string) string {
	if strings.HasSuffix(s, ";") {
		return s[:len(s)-1] + `\;`
	}
	return s
}

// Has says whether a tmux session of that name exists.
func (t *Tmux) Has(ctx context.Context, name thread.Name) bool {
	_, err := t.run(ctx, "has-session", "-t", target(name))
	return err == nil
}

// NewSession starts argv detached in dir at the given size.
func (t *Tmux) NewSession(ctx context.Context, name thread.Name, title, dir string, env []string, argv []string, cols, rows int) error {
	return t.newSession(ctx, name, title, dir, env, argv, cols, rows, "")
}

// NewSetupSession is NewSession for a shell that runs the set-up command of the thread setup, which tmux tags in the same
// call, so a listing never shows the shell without it.
func (t *Tmux) NewSetupSession(ctx context.Context, name thread.Name, title, dir string, env []string, argv []string, cols, rows int, setup string) error {
	return t.newSession(ctx, name, title, dir, env, argv, cols, rows, setup)
}

func (t *Tmux) newSession(ctx context.Context, name thread.Name, title, dir string, env []string, argv []string, cols, rows int, setup string) error {
	args := []string{
		"new-session", "-d", "-s", name.String(), "-c", dir,
		"-x", strconv.Itoa(cols), "-y", strconv.Itoa(rows),
	}
	client := t.cleanEnv()
	for _, kv := range env {
		args = append(args, "-e", kv)
		// tmux gives a new pane the PATH of the client that starts it, whatever -e says.
		if strings.HasPrefix(kv, "PATH=") {
			client = append(client, kv)
		}
	}
	args = append(args, "--")
	args = append(args, argv...)
	args = append(args, ";", "set-option", "-t", target(name), titleOption, arg(oneLine(title)))
	if setup != "" {
		args = append(args, ";", "set-option", "-t", target(name), setupOption, arg(setup))
	}
	if _, err := t.runWith(ctx, client, args...); err != nil {
		return fmt.Errorf("starting session %s: %w", name, err)
	}
	return nil
}

// Kill stops a session and every process under its pane. tmux only hangs the pane up, and a child that ignores
// SIGHUP or runs in a process group of its own would outlive the session.
func (t *Tmux) Kill(ctx context.Context, name thread.Name) error {
	var procs map[int]proc
	if out, err := t.run(ctx, "display-message", "-p", "-t", target(name), "#{pane_pid}"); err == nil {
		pid, _ := strconv.Atoi(strings.TrimSpace(out))
		if all, err := processes(ctx); err == nil && pid > 0 {
			procs = tree(all, pid)
		}
	}
	if _, err := t.run(ctx, "kill-session", "-t", target(name)); err != nil {
		return fmt.Errorf("stopping session %s: %w", name, err)
	}
	stopTree(ctx, procs)
	return nil
}

func (t *Tmux) Rename(ctx context.Context, name thread.Name, title string) error {
	if _, err := t.run(ctx, "set-option", "-t", target(name), titleOption, arg(oneLine(title))); err != nil {
		return fmt.Errorf("renaming session %s: %w", name, err)
	}
	return nil
}

// SetIssue records which GitHub issue a session was started for.
func (t *Tmux) SetIssue(ctx context.Context, name thread.Name, issue int) error {
	if _, err := t.run(ctx, "set-option", "-t", target(name), issueOption, strconv.Itoa(issue)); err != nil {
		return fmt.Errorf("tagging session %s: %w", name, err)
	}
	return nil
}

// SetAccess records a session's access.
func (t *Tmux) SetAccess(ctx context.Context, name thread.Name, access thread.Access) error {
	if err := plain(string(access)); err != nil {
		return fmt.Errorf("recording the access of session %s: %w", name, err)
	}
	if _, err := t.run(ctx, "set-option", "-t", target(name), accessOption, string(access)); err != nil {
		return fmt.Errorf("recording the access of session %s: %w", name, err)
	}
	return nil
}

// SetFork records the session a fork was forked from.
func (t *Tmux) SetFork(ctx context.Context, name thread.Name, from string) error {
	if err := plain(from); err != nil {
		return fmt.Errorf("recording the fork source of session %s: %w", name, err)
	}
	if _, err := t.run(ctx, "set-option", "-t", target(name), forkOption, from); err != nil {
		return fmt.Errorf("tagging fork %s: %w", name, err)
	}
	return nil
}

// SetSide marks a session as a side chat of the thread its fork tag names.
func (t *Tmux) SetSide(ctx context.Context, name thread.Name) error {
	if _, err := t.run(ctx, "set-option", "-t", target(name), sideOption, "1"); err != nil {
		return fmt.Errorf("tagging side chat %s: %w", name, err)
	}
	return nil
}

// SetGrant records the grant of an orchestrator: the most access a thread it starts, wakes or messages may have.
func (t *Tmux) SetGrant(ctx context.Context, name thread.Name, grant thread.Access) error {
	if err := plain(string(grant)); err != nil {
		return fmt.Errorf("recording the grant of session %s: %w", name, err)
	}
	if _, err := t.run(ctx, "set-option", "-t", target(name), grantOption, string(grant)); err != nil {
		return fmt.Errorf("recording the grant of session %s: %w", name, err)
	}
	return nil
}

// SetBranch records the branch a thread works on.
func (t *Tmux) SetBranch(ctx context.Context, name thread.Name, branch string) error {
	if err := plain(branch); err != nil {
		return fmt.Errorf("recording the branch of session %s: %w", name, err)
	}
	if _, err := t.run(ctx, "set-option", "-t", target(name), branchOption, branch); err != nil {
		return fmt.Errorf("recording the branch of session %s: %w", name, err)
	}
	return nil
}

// SetParent records the thread that delegated to a session.
func (t *Tmux) SetParent(ctx context.Context, name thread.Name, parent string) error {
	if err := plain(parent); err != nil {
		return fmt.Errorf("recording the parent of session %s: %w", name, err)
	}
	if _, err := t.run(ctx, "set-option", "-t", target(name), parentOption, parent); err != nil {
		return fmt.Errorf("tagging the parent of session %s: %w", name, err)
	}
	return nil
}

// SetAction records the queue action a session was started with.
func (t *Tmux) SetAction(ctx context.Context, name thread.Name, action string) error {
	if err := plain(action); err != nil {
		return fmt.Errorf("recording the action of session %s: %w", name, err)
	}
	if _, err := t.run(ctx, "set-option", "-t", target(name), actionOption, action); err != nil {
		return fmt.Errorf("recording the action of session %s: %w", name, err)
	}
	return nil
}

// SetProvider records the agent a session runs.
func (t *Tmux) SetProvider(ctx context.Context, name thread.Name, provider string) error {
	if err := plain(provider); err != nil {
		return fmt.Errorf("recording the agent of session %s: %w", name, err)
	}
	if _, err := t.run(ctx, "set-option", "-t", target(name), providerOption, provider); err != nil {
		return fmt.Errorf("recording the agent of session %s: %w", name, err)
	}
	return nil
}

// SetModel records the model and effort a session's agent runs, and whether it runs fast.
func (t *Tmux) SetModel(ctx context.Context, name thread.Name, model, effort string, fast bool) error {
	if err := plain(model, effort); err != nil {
		return fmt.Errorf("recording the model of session %s: %w", name, err)
	}
	flag := ""
	if fast {
		flag = "1"
	}
	if _, err := t.run(ctx, "set-option", "-t", target(name), modelOption, model, ";", "set-option", "-t", target(name), effortOption, effort, ";", "set-option", "-t", target(name), fastOption, flag); err != nil {
		return fmt.Errorf("recording the model of session %s: %w", name, err)
	}
	return nil
}

// AttachArgv is the command that shows a shell in a terminal.
func (t *Tmux) AttachArgv(name thread.Name) []string {
	return t.argv("attach-session", "-t", target(name))
}

// Redraw makes tmux paint the whole screen of the client on tty again.
func (t *Tmux) Redraw(ctx context.Context, tty string) error {
	if _, err := t.run(ctx, "refresh-client", "-t", tty); err != nil {
		return fmt.Errorf("redrawing the client on %s: %w", tty, err)
	}
	return nil
}

// Env is the environment for a process that attaches to the server.
func (t *Tmux) Env() []string { return t.cleanEnv() }

// plain refuses a value with a tab or a line break: ListAll splits the tags of a session on them, so one in a tag
// would move the tags after it.
func plain(values ...string) error {
	for _, v := range values {
		if strings.ContainsAny(v, "\t\r\n") {
			return fmt.Errorf("%q has a tab or a line break", v)
		}
	}
	return nil
}

// oneLine keeps a title from breaking the tab-separated list: tabs and line breaks become spaces.
func oneLine(title string) string { return strings.Join(strings.Fields(title), " ") }
