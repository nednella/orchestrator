package term

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/nednella/orchestrator/internal/thread"
	"github.com/nednella/orchestrator/internal/tmuxtest"
)

// newTestTmux starts nothing: it only points at a private socket, which the
// cleanup stops. A test must never touch the default socket.
func newTestTmux(t *testing.T) *Tmux {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	dir, err := os.MkdirTemp("", "orcterm")
	if err != nil {
		t.Fatal(err)
	}
	socket := fmt.Sprintf("orctest-term-%d", os.Getpid())
	tmux, err := NewTmux(socket, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		tmuxtest.Stop(socket)
		os.RemoveAll(dir)
	})
	return tmux
}

func TestSessionLifecycle(t *testing.T) {
	tmux := newTestTmux(t)
	ctx := context.Background()

	if infos, err := list(tmux, ctx); err != nil || len(infos) != 0 {
		t.Fatalf("List without a server = %v, %v", infos, err)
	}

	name := thread.Name{Project: "demo", Token: "a1"}
	dir := t.TempDir()
	if err := tmux.NewSession(ctx, name, "first agent", dir, []string{"ORCHESTRATOR_THREAD=demo/a1"}, []string{"sleep", "60"}, 100, 30); err != nil {
		t.Fatal(err)
	}
	other := thread.Name{Project: "demo", Token: "b2"}
	if err := tmux.NewSession(ctx, other, "tabs\tand ünïcode", dir, nil, []string{"sleep", "60"}, 100, 30); err != nil {
		t.Fatal(err)
	}

	for _, n := range []thread.Name{name, other} {
		if err := tmux.SetAccess(ctx, n, thread.Supervised); err != nil {
			t.Fatal(err)
		}
	}
	if err := tmux.SetIssue(ctx, name, 394); err != nil {
		t.Fatal(err)
	}
	if err := tmux.SetModel(ctx, name, "opus", "high", true); err != nil {
		t.Fatal(err)
	}
	infos, err := list(tmux, ctx)
	if err != nil || len(infos) != 2 {
		t.Fatalf("List = %v, %v", infos, err)
	}
	byName := map[thread.Name]Info{}
	for _, in := range infos {
		byName[in.Name] = in
	}
	if got := byName[other].Title; got != "tabs and ünïcode" {
		t.Errorf("second title = %q", got)
	}
	if got := byName[name]; got.Model != "opus" || got.Effort != "high" || !got.Fast {
		t.Errorf("first model = %q, effort = %q, fast = %v", got.Model, got.Effort, got.Fast)
	}
	if got := byName[other]; got.Model != "" || got.Effort != "" || got.Fast {
		t.Errorf("second model = %q, effort = %q, fast = %v, want none", got.Model, got.Effort, got.Fast)
	}
	if byName[name].Issue != "394" || byName[other].Issue != "" {
		t.Errorf("issues = %q and %q", byName[name].Issue, byName[other].Issue)
	}
	if got := byName[name]; got.Title != "first agent" || !strings.HasSuffix(got.Path, dir[strings.LastIndex(dir, "/"):]) || got.Created.IsZero() {
		t.Errorf("first session = %+v", got)
	}

	if err := tmux.Rename(ctx, name, "renamed"); err != nil {
		t.Fatal(err)
	}
	if infos, _ = list(tmux, ctx); !strings.Contains(fmt.Sprint(infos), "renamed") {
		t.Errorf("rename did not show: %v", infos)
	}

	if err := tmux.Kill(ctx, name); err != nil {
		t.Fatal(err)
	}
	if infos, _ = list(tmux, ctx); len(infos) != 1 || infos[0].Name != other {
		t.Errorf("after kill: %v", infos)
	}
	if err := tmux.Kill(ctx, name); err == nil {
		t.Error("killing a session twice succeeded")
	}
}

// paneScript leaves the children a session's agent can leave: one that ignores SIGHUP and SIGTERM, one in a
// process group of its own, one that moves to a session of its own after Kill has looked, and one whose parent has
// exited. All of them ignore SIGHUP and SIGTERM, as the trap is inherited. It writes their pids and its own to the
// file in $1.
const paneScript = `trap "" HUP TERM
sleep 300 & echo $! >> "$1"
set -m; sleep 301 & echo $! >> "$1"; set +m
perl -e 'use POSIX; select(undef, undef, undef, 0.5); setsid(); sleep 302' & echo $! >> "$1"
(sleep 303 & echo $! >> "$1")
echo $$ >> "$1"
wait`

func TestKillStopsEveryProcessUnderThePane(t *testing.T) {
	tmux := newTestTmux(t)
	ctx := context.Background()
	pidFile := filepath.Join(t.TempDir(), "pids")
	name := thread.Name{Project: "demo", Token: "k1"}
	if err := tmux.NewSession(ctx, name, "agent", t.TempDir(), nil, []string{"sh", "-c", paneScript, "sh", pidFile}, 100, 30); err != nil {
		t.Fatal(err)
	}
	bystander := exec.Command("sleep", "60")
	if err := bystander.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = bystander.Process.Kill(); _ = bystander.Wait() }()
	var pids []int
	for range 100 {
		data, _ := os.ReadFile(pidFile)
		if pids = pidsIn(string(data)); len(pids) == 5 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(pids) != 5 {
		t.Fatalf("the pane wrote pids %v", pids)
	}
	t.Cleanup(func() {
		for _, pid := range pids {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})

	if err := tmux.Kill(ctx, name); err != nil {
		t.Fatal(err)
	}
	for _, pid := range pids {
		if !gone(pid) {
			t.Errorf("process %d outlived the session", pid)
		}
	}
	if err := syscall.Kill(bystander.Process.Pid, 0); err != nil {
		t.Errorf("a process outside the session was stopped: %v", err)
	}
}

func pidsIn(s string) []int {
	var pids []int
	for _, f := range strings.Fields(s) {
		if pid, err := strconv.Atoi(f); err == nil {
			pids = append(pids, pid)
		}
	}
	return pids
}

// gone waits for pid to stop existing; once its parent is gone too, launchd reaps it.
func gone(pid int) bool {
	for range 50 {
		if syscall.Kill(pid, 0) != nil {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

func TestAccessTag(t *testing.T) {
	tmux := newTestTmux(t)
	ctx := context.Background()
	full, read, untagged := thread.Name{Project: "demo", Token: "a1"}, thread.Name{Project: "demo", Token: "b2"}, thread.Name{Project: "demo", Token: "c3"}
	for _, n := range []thread.Name{full, read, untagged} {
		if err := tmux.NewSession(ctx, n, "title", t.TempDir(), nil, []string{"sleep", "60"}, 100, 30); err != nil {
			t.Fatal(err)
		}
	}
	if err := tmux.SetAccess(ctx, full, thread.Full); err != nil {
		t.Fatal(err)
	}
	if err := tmux.SetAccess(ctx, read, thread.Read); err != nil {
		t.Fatal(err)
	}
	infos, err := list(tmux, ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := map[thread.Name]thread.Access{full: thread.Full, read: thread.Read}
	for _, in := range infos {
		if in.Access != want[in.Name] {
			t.Errorf("%s: access = %q, want %q", in.Name, in.Access, want[in.Name])
		}
	}
	if len(infos) != len(want) {
		t.Errorf("listed %d sessions, want %d: the one with no access tag is not a thread of this build", len(infos), len(want))
	}
}

func TestSideTag(t *testing.T) {
	tmux := newTestTmux(t)
	ctx := context.Background()
	side, fork := thread.Name{Project: "demo", Token: "a1"}, thread.Name{Project: "demo", Token: "b2"}
	for _, n := range []thread.Name{side, fork} {
		if err := tmux.NewSession(ctx, n, "title", t.TempDir(), nil, []string{"sleep", "60"}, 100, 30); err != nil {
			t.Fatal(err)
		}
		if err := tmux.SetAccess(ctx, n, thread.Read); err != nil {
			t.Fatal(err)
		}
		if err := tmux.SetFork(ctx, n, "demo/parent00"); err != nil {
			t.Fatal(err)
		}
	}
	if err := tmux.SetSide(ctx, side); err != nil {
		t.Fatal(err)
	}
	infos, err := list(tmux, ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range infos {
		if in.Side != (in.Name == side) || in.Fork != "demo/parent00" {
			t.Errorf("%s: side %v, fork %q", in.Name, in.Side, in.Fork)
		}
	}
}

func TestProviderTag(t *testing.T) {
	tmux := newTestTmux(t)
	ctx := context.Background()
	tagged, old := thread.Name{Project: "demo", Token: "a1"}, thread.Name{Project: "demo", Token: "b2"}
	for _, n := range []thread.Name{tagged, old} {
		if err := tmux.NewSession(ctx, n, "title", t.TempDir(), nil, []string{"sleep", "60"}, 100, 30); err != nil {
			t.Fatal(err)
		}
		if err := tmux.SetAccess(ctx, n, thread.Read); err != nil {
			t.Fatal(err)
		}
	}
	if err := tmux.SetProvider(ctx, tagged, "other"); err != nil {
		t.Fatal(err)
	}
	infos, err := list(tmux, ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := map[thread.Name]string{tagged: "other", old: ""}
	if len(infos) != len(want) {
		t.Errorf("listed %d sessions, want %d", len(infos), len(want))
	}
	for _, in := range infos {
		if in.Provider != want[in.Name] {
			t.Errorf("%s: provider %q, want %q", in.Name, in.Provider, want[in.Name])
		}
	}
}

func TestGrantTag(t *testing.T) {
	tmux := newTestTmux(t)
	ctx := context.Background()
	orchestrator, plain, odd := thread.Name{Project: "demo", Token: "a1"}, thread.Name{Project: "demo", Token: "b2"}, thread.Name{Project: "demo", Token: "c3"}
	for _, n := range []thread.Name{orchestrator, plain, odd} {
		if err := tmux.NewSession(ctx, n, "title", t.TempDir(), nil, []string{"sleep", "60"}, 100, 30); err != nil {
			t.Fatal(err)
		}
		if err := tmux.SetAccess(ctx, n, thread.Read); err != nil {
			t.Fatal(err)
		}
	}
	if err := tmux.SetGrant(ctx, orchestrator, thread.Full); err != nil {
		t.Fatal(err)
	}
	if err := tmux.SetGrant(ctx, odd, "admin"); err != nil {
		t.Fatal(err)
	}
	infos, err := list(tmux, ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := map[thread.Name]thread.Access{orchestrator: thread.Full, plain: "", odd: ""}
	for _, in := range infos {
		if in.Grant != want[in.Name] {
			t.Errorf("%s: grant %q, want %q", in.Name, in.Grant, want[in.Name])
		}
	}
}

func TestListSkipsSessionsOrchestratorDidNotMake(t *testing.T) {
	tmux := newTestTmux(t)
	ctx := context.Background()
	if _, err := tmux.run(ctx, "new-session", "-d", "-s", "not-ours", "sleep", "60"); err != nil {
		t.Fatal(err)
	}
	if infos, err := list(tmux, ctx); err != nil || len(infos) != 0 {
		t.Errorf("List = %v, %v", infos, err)
	}
}

func TestShellSessionsAreListedApart(t *testing.T) {
	tmux := newTestTmux(t)
	ctx := context.Background()
	agent, shell := thread.Name{Project: "demo", Token: "a1"}, thread.Name{Project: "demo", Shell: 1}
	if tmux.Has(ctx, shell) {
		t.Fatal("Has without a server is true")
	}
	for _, n := range []thread.Name{agent, shell} {
		if err := tmux.NewSession(ctx, n, "title", t.TempDir(), nil, []string{"sleep", "60"}, 100, 30); err != nil {
			t.Fatal(err)
		}
	}
	if err := tmux.SetAccess(ctx, agent, thread.Supervised); err != nil {
		t.Fatal(err)
	}
	infos, shells, err := tmux.ListAll(ctx)
	if err != nil || len(infos) != 1 || infos[0].Name != agent || len(shells) != 1 || shells[0].Name != shell {
		t.Fatalf("ListAll = %v, %v, %v", infos, shells, err)
	}
	if infos, err = list(tmux, ctx); err != nil || len(infos) != 1 {
		t.Errorf("List = %v, %v", infos, err)
	}
	if !tmux.Has(ctx, shell) || !tmux.Has(ctx, agent) || tmux.Has(ctx, thread.Name{Project: "demo", Token: "b2"}) || tmux.Has(ctx, thread.Name{Project: "dem", Shell: 1}) {
		t.Error("Has gave a wrong answer")
	}
}

func TestShellListsItsStartFolderAndItsFolderNow(t *testing.T) {
	tmux := newTestTmux(t)
	ctx := context.Background()
	first, second := thread.Name{Project: "demo", Shell: 1}, thread.Name{Project: "demo", Shell: 2}
	dirs := map[thread.Name]string{first: t.TempDir(), second: t.TempDir()}
	for n, dir := range dirs {
		if err := tmux.NewSession(ctx, n, "shell", dir, nil, []string{"sleep", "60"}, 100, 30); err != nil {
			t.Fatal(err)
		}
	}
	byShell := func(a, b Shell) int { return a.Name.Shell - b.Name.Shell }
	// Until a pane's child has run sleep, tmux names the pane's command tmux.
	var shells []Shell
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(25 * time.Millisecond) {
		var err error
		_, shells, err = tmux.ListAll(ctx)
		if err != nil || len(shells) != 2 {
			t.Fatalf("ListAll shells = %+v, %v", shells, err)
		}
		if !slices.ContainsFunc(shells, func(sh Shell) bool { return sh.Command != "sleep" }) || time.Now().After(deadline) {
			break
		}
	}
	slices.SortFunc(shells, byShell)
	for _, sh := range shells {
		if sh.PID == 0 || sh.Folder != dirs[sh.Name] || sh.Command != "sleep" {
			t.Errorf("shell %s = %+v; want the folder %s", sh.Name, sh, dirs[sh.Name])
		}
	}
	paths, err := tmux.ShellPaths(ctx)
	slices.SortFunc(paths, byShell)
	if err != nil || len(paths) != 2 || paths[0].Name != first || paths[1].Name != second {
		t.Errorf("ShellPaths = %+v, %v", paths, err)
	}
}

func TestListGivesThePanesProcessUnderTheServer(t *testing.T) {
	tmux := newTestTmux(t)
	ctx := context.Background()
	if pid, err := tmux.ServerPID(ctx); err != nil || pid != 0 {
		t.Fatalf("ServerPID without a server = %d, %v", pid, err)
	}
	name := thread.Name{Project: "demo", Token: "a1"}
	if err := tmux.NewSession(ctx, name, "title", t.TempDir(), nil, []string{"sleep", "60"}, 100, 30); err != nil {
		t.Fatal(err)
	}
	if err := tmux.SetAccess(ctx, name, thread.Supervised); err != nil {
		t.Fatal(err)
	}
	infos, err := list(tmux, ctx)
	if err != nil || len(infos) != 1 {
		t.Fatalf("List = %v, %v", infos, err)
	}
	server, err := tmux.ServerPID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	parent, err := exec.Command("ps", "-o", "ppid=", "-p", strconv.Itoa(infos[0].PID)).Output()
	if err != nil || strings.TrimSpace(string(parent)) != strconv.Itoa(server) {
		t.Errorf("pane %d has parent %q, want the server %d (%v)", infos[0].PID, parent, server, err)
	}
}

func list(t *Tmux, ctx context.Context) ([]Info, error) {
	infos, _, err := t.ListAll(ctx)
	return infos, err
}

func TestTargetsMatchTheWholeName(t *testing.T) {
	tmux := newTestTmux(t)
	ctx := context.Background()
	one, ten := thread.Name{Project: "p", Token: "a1"}, thread.Name{Project: "p", Token: "a10"}
	for _, n := range []thread.Name{one, ten} {
		if err := tmux.NewSession(ctx, n, "title", t.TempDir(), nil, []string{"sleep", "60"}, 100, 30); err != nil {
			t.Fatal(err)
		}
	}
	if err := tmux.Rename(ctx, one, "renamed"); err != nil {
		t.Fatal(err)
	}
	if err := tmux.SetIssue(ctx, one, 7); err != nil {
		t.Fatal(err)
	}
	infos, _ := list(tmux, ctx)
	for _, in := range infos {
		if in.Name == ten && (in.Title != "title" || in.Issue != "") {
			t.Errorf("p/a10 changed with p/1: %+v", in)
		}
	}
	if err := tmux.Kill(ctx, one); err != nil {
		t.Fatal(err)
	}
	if !tmux.Has(ctx, ten) || tmux.Has(ctx, one) {
		t.Error("killing p/a1 did not leave exactly p/a10")
	}
	if err := tmux.Kill(ctx, one); err == nil {
		t.Error("killing p/a1 again hit p/a10")
	}
}

func TestTrailingSemicolonSurvives(t *testing.T) {
	tmux := newTestTmux(t)
	ctx := context.Background()
	name := thread.Name{Project: "demo", Token: "a1"}
	if err := tmux.NewSession(ctx, name, "fix a;", t.TempDir(), nil, []string{"cat"}, 100, 30); err != nil {
		t.Fatal(err)
	}
	if err := tmux.Rename(ctx, name, "then b;"); err != nil {
		t.Fatal(err)
	}
	if err := tmux.SetAccess(ctx, name, thread.Supervised); err != nil {
		t.Fatal(err)
	}
	infos, _ := list(tmux, ctx)
	if len(infos) != 1 || infos[0].Title != "then b;" {
		t.Fatalf("title = %+v", infos)
	}
}

func TestListFailureIsNotNoSessions(t *testing.T) {
	for msg, want := range map[string]bool{
		"tmux list-sessions: exit status 1: no server running on /tmp/x":                            true,
		"tmux list-sessions: exit status 1: error connecting to /tmp/x (No such file or directory)": true,
		"tmux list-sessions: exit status 1: error connecting to /tmp/x (Permission denied)":         false,
		"tmux list-sessions: exit status 1: protocol version mismatch":                              false,
	} {
		if got := noServer(msg); got != want {
			t.Errorf("noServer(%q) = %v", msg, got)
		}
	}
}

func TestWithEnvReplacesTheProcessEnvironment(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		env  []string
		want []string
	}{
		{"its own", []string{"A=1", "ORCHESTRATOR_THREAD=x/1", "TMUX=/t", "B=2"}, []string{"A=1", "B=2"}},
		{"none", []string{}, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			base := &Tmux{socket: "unused"}
			before := slices.Clone(tt.env)
			got := base.WithEnv(tt.env).cleanEnv()
			if !slices.Equal(got, tt.want) {
				t.Errorf("cleanEnv = %v, want %v", got, tt.want)
			}
			if !slices.Equal(tt.env, before) {
				t.Errorf("cleanEnv changed the environment it was given to %v", tt.env)
			}
			if base.env != nil {
				t.Error("WithEnv changed the Tmux it was called on")
			}
		})
	}
}

func TestCleanEnvDropsInheritedThread(t *testing.T) {
	t.Setenv("TMUX", "/tmp/tmux-1/default,1,0")
	t.Setenv("ORCHESTRATOR_THREAD", "other/abc")
	t.Setenv("ORCHESTRATOR_CONTROL", "/other/control.sock")
	t.Setenv("ORCHESTRATOR_PROJECT", "other")
	t.Setenv("ORCHESTRATOR_KEEP", "yes")
	env := strings.Join(newTestTmux(t).cleanEnv(), "\n")
	for _, name := range inherited {
		if strings.Contains(env, name+"=") {
			t.Errorf("%s was passed on", name)
		}
	}
	if !strings.Contains(env, "ORCHESTRATOR_KEEP=yes") {
		t.Error("an unrelated variable was dropped")
	}
}

func TestPanesGetNoGitRepoOfTheApp(t *testing.T) {
	dir := t.TempDir()
	// An app started by a git hook has these.
	tmux := newTestTmux(t).WithEnv(append(os.Environ(), "GIT_DIR=/elsewhere/.git", "GIT_WORK_TREE=/elsewhere", "GIT_INDEX_FILE=/elsewhere/.git/index"))
	script := `echo "${GIT_DIR-none} ${GIT_WORK_TREE-none} ${GIT_INDEX_FILE-none}" > git; sleep 60`
	if err := tmux.NewSession(context.Background(), thread.Name{Project: "demo", Token: "a1"}, "first", dir, nil, []string{"sh", "-c", script}, 100, 30); err != nil {
		t.Fatal(err)
	}
	var got []byte
	for range 50 {
		if got, _ = os.ReadFile(filepath.Join(dir, "git")); len(got) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if strings.TrimSpace(string(got)) != "none none none" {
		t.Errorf("the pane got the app's git repo: %q", got)
	}
}

func TestShellPathsNamesEachShellsFolder(t *testing.T) {
	tmux := newTestTmux(t)
	ctx := context.Background()
	if paths, err := tmux.ShellPaths(ctx); err != nil || len(paths) != 0 {
		t.Fatalf("ShellPaths without a server = %v, %v", paths, err)
	}
	start, moved, agentDir := t.TempDir(), t.TempDir(), t.TempDir()
	shell, second := thread.Name{Project: "demo", Shell: 1}, thread.Name{Project: "demo", Shell: 2}
	if err := tmux.NewSession(ctx, shell, "shell", start, nil, []string{"sleep", "60"}, 100, 30); err != nil {
		t.Fatal(err)
	}
	if err := tmux.NewSession(ctx, second, "shell", start, nil, []string{"sh", "-c", fmt.Sprintf("cd %q && exec sleep 60", moved)}, 100, 30); err != nil {
		t.Fatal(err)
	}
	if err := tmux.NewSession(ctx, thread.Name{Project: "demo", Token: "a1"}, "agent", agentDir, nil, []string{"sleep", "60"}, 100, 30); err != nil {
		t.Fatal(err)
	}
	resolved := func(p string) string { r, _ := filepath.EvalSymlinks(p); return r }
	paths := map[thread.Name]string{}
	for range 50 {
		shells, err := tmux.ShellPaths(ctx)
		if err != nil {
			t.Fatal(err)
		}
		clear(paths)
		for _, sh := range shells {
			paths[sh.Name] = sh.Path
		}
		if resolved(paths[second]) == resolved(moved) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(paths) != 2 || resolved(paths[shell]) != resolved(start) || resolved(paths[second]) != resolved(moved) {
		t.Errorf("ShellPaths = %v, want %s in %s and %s in %s, and no agent", paths, shell, start, second, moved)
	}
}

func TestNewSessionGivesThePaneItsPath(t *testing.T) {
	tmux := newTestTmux(t)
	ctx := context.Background()
	// The server is up first, so the pane cannot get the PATH from the server's start.
	if err := tmux.NewSession(ctx, thread.Name{Project: "demo", Token: "a1"}, "first", t.TempDir(), nil, []string{"sleep", "60"}, 100, 30); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "path")
	path := "PATH=" + dir + string(os.PathListSeparator) + os.Getenv("PATH")
	if err := tmux.NewSession(ctx, thread.Name{Project: "demo", Token: "a2"}, "second", dir, []string{path}, []string{"sh", "-c", `echo "$PATH" > path; sleep 60`}, 100, 30); err != nil {
		t.Fatal(err)
	}
	var got []byte
	for range 50 {
		if got, _ = os.ReadFile(out); len(got) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if want := strings.TrimPrefix(path, "PATH="); strings.TrimSpace(string(got)) != want {
		t.Errorf("the pane's PATH = %q, want %q", got, want)
	}
}

func TestOptionValuesWithATabOrLineBreakAreRefused(t *testing.T) {
	tmux := newTestTmux(t)
	ctx := context.Background()
	name := thread.Name{Project: "demo", Token: "a1"}
	if err := tmux.NewSession(ctx, name, "title", t.TempDir(), nil, []string{"sleep", "60"}, 100, 30); err != nil {
		t.Fatal(err)
	}
	if err := tmux.SetAccess(ctx, name, thread.Supervised); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		set  func(value string) error
	}{
		{"access", func(v string) error { return tmux.SetAccess(ctx, name, thread.Access(v)) }},
		{"fork", func(v string) error { return tmux.SetFork(ctx, name, v) }},
		{"branch", func(v string) error { return tmux.SetBranch(ctx, name, v) }},
		{"parent", func(v string) error { return tmux.SetParent(ctx, name, v) }},
		{"action", func(v string) error { return tmux.SetAction(ctx, name, v) }},
		{"model", func(v string) error { return tmux.SetModel(ctx, name, v, "high", false) }},
		{"effort", func(v string) error { return tmux.SetModel(ctx, name, "opus", v, false) }},
	}
	for _, tt := range tests {
		for _, bad := range []string{"x\ty", "x\ny", "x\ry"} {
			t.Run(fmt.Sprintf("%s %q", tt.name, bad), func(t *testing.T) {
				if err := tt.set(bad); err == nil {
					t.Error("the value was taken")
				}
			})
		}
	}
	infos, err := list(tmux, ctx)
	if err != nil || len(infos) != 1 || infos[0].Name != name || infos[0].Access != thread.Supervised || infos[0].Branch != "" || infos[0].Parent != "" {
		t.Fatalf("after the refusals the list is %+v, %v", infos, err)
	}
}

func TestATitleWithLineBreaksStaysOneLine(t *testing.T) {
	tmux := newTestTmux(t)
	ctx := context.Background()
	name := thread.Name{Project: "demo", Token: "a1"}
	if err := tmux.NewSession(ctx, name, "fix\tthe\nbug\r\nnow", t.TempDir(), nil, []string{"sleep", "60"}, 100, 30); err != nil {
		t.Fatal(err)
	}
	if err := tmux.SetAccess(ctx, name, thread.Supervised); err != nil {
		t.Fatal(err)
	}
	if err := tmux.Rename(ctx, name, "ask\there\nplease"); err != nil {
		t.Fatal(err)
	}
	infos, err := list(tmux, ctx)
	if err != nil || len(infos) != 1 || infos[0].Title != "ask here please" {
		t.Fatalf("list = %+v, %v", infos, err)
	}
}
