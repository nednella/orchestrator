package threads_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nednella/orchestrator/desktop/internal/apptest"
	"github.com/nednella/orchestrator/desktop/threads"
	"github.com/nednella/orchestrator/internal/project"
	"github.com/nednella/orchestrator/internal/thread"
)

// addProject adds a project in a folder of its own and makes main current again. It returns the new project's key.
func addProject(t *testing.T, h *apptest.Harness) string {
	t.Helper()
	snap, err := h.AddProjectDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.SwitchProject("main"); err != nil {
		t.Fatal(err)
	}
	return snap.Project.Key
}

func listsProject(h *apptest.Harness, key string) bool {
	return slices.ContainsFunc(h.Threads().Projects(), func(p threads.Project) bool { return p.Key == key })
}

func configHas(t *testing.T, h *apptest.Harness, key string) bool {
	t.Helper()
	cfg, err := project.Load(h.Conf)
	if err != nil {
		t.Fatal(err)
	}
	return slices.ContainsFunc(cfg.Projects, func(p project.Project) bool { return p.Key() == key })
}

// told are the ids the events of that name carry, oldest first.
func told(h *apptest.Harness, event, field string) []string {
	var out []string
	for _, p := range h.Rec.All(event) {
		if m, ok := p.(map[string]string); ok {
			out = append(out, m[field])
		}
	}
	return out
}

func TestForgetDeletesTheProjectsThreads(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	asleep, err := h.NewThreadIn("Asleep work", "", "supervised", "worktree")
	if err != nil {
		t.Fatal(err)
	}
	if asleep.Worktree == "" {
		t.Fatalf("the thread has no worktree: %+v", asleep)
	}
	live, err := h.StartThread("live", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.SettleThread(asleep.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the thread asleep", func() bool { return stateOf(h, asleep.ID) == "settled" })
	other := addProject(t, h)
	made := filepath.Join(h.State, "data", "main", "worktrees.json")
	if data, _ := os.ReadFile(made); !strings.Contains(string(data), asleep.ID) {
		t.Fatalf("worktrees.json has no record of the thread before the forget: %s", data)
	}

	if _, err := h.Threads().ForgetAndWait("main"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{asleep.ID, live.ID} {
		chatLog, _ := hostFiles(h, id)
		if inList(h.Threads().List(), id) || hasState(t, h, id) || exists(chatLog) || tmuxHas(h, id) {
			t.Errorf("thread %s: listed %v, state file %v, chat log %v, running %v; want it deleted", id, inList(h.Threads().List(), id), hasState(t, h, id), exists(chatLog), tmuxHas(h, id))
		}
	}
	if !exists(asleep.Worktree) {
		t.Error("the worktree went")
	}
	if data, _ := os.ReadFile(made); strings.Contains(string(data), asleep.ID) {
		t.Errorf("worktrees.json still has the record of the deleted thread: %s", data)
	}
	if got := gitIn(t, h.Dir, "branch", "--list", asleep.Branch); !strings.Contains(got, asleep.Branch) {
		t.Errorf("the branch %s went: %q", asleep.Branch, got)
	}
	if listsProject(h, "main") || configHas(t, h, "main") {
		t.Errorf("main: listed %v, in the config %v; want neither", listsProject(h, "main"), configHas(t, h, "main"))
	}
	if !listsProject(h, other) || !configHas(t, h, other) {
		t.Error("the other project went too")
	}
	if got := told(h, "delete:done", "id"); !slices.Contains(got, asleep.ID) || !slices.Contains(got, live.ID) || len(got) != 2 {
		t.Errorf("delete:done for %q, want both threads", got)
	}
	if got := told(h, "forget:done", "project"); !slices.Equal(got, []string{"main"}) {
		t.Errorf("forget:done for %q, want main once", got)
	}
}

func TestForgetKeepsAChildInAnotherProject(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	parent, err := h.StartThread("parent", "")
	if err != nil {
		t.Fatal(err)
	}
	other := addProject(t, h)
	child, err := h.Threads().CreateChild(context.Background(), threads.ChildOptions{Parent: parent.ID, Task: "read the docs", Access: thread.Read, Project: other, Where: threads.WhereFolder})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := h.Threads().ForgetAndWait("main"); err != nil {
		t.Fatal(err)
	}
	if inList(h.Threads().List(), parent.ID) {
		t.Error("the parent is still listed")
	}
	if !inList(h.Threads().ListOf(other), child.ID) || !tmuxHas(h, child.ID) {
		t.Errorf("the child in the other project: listed %v, running %v; want it kept", inList(h.Threads().ListOf(other), child.ID), tmuxHas(h, child.ID))
	}
}

func TestForgetDeletesASideChatBeforeItsThread(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	parent := talkedThread(t, h)
	side := sideChat(t, h, parent.ID)
	addProject(t, h)

	if _, err := h.Threads().ForgetAndWait("main"); err != nil {
		t.Fatal(err)
	}
	got := told(h, "delete:done", "id")
	if i, j := slices.Index(got, side.ID), slices.Index(got, parent.ID); i < 0 || j < 0 || i > j {
		t.Errorf("delete:done for %q, want the side chat %s before its thread %s", got, side.ID, parent.ID)
	}
	for _, id := range []string{side.ID, parent.ID} {
		if !gone(t, h, id)() {
			t.Errorf("thread %s is still there", id)
		}
	}
}

func TestForgetMovesTheCurrentProject(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	other := addProject(t, h)
	if _, err := h.SwitchProject(other); err != nil {
		t.Fatal(err)
	}
	cur, err := h.Threads().Forget(other)
	if err != nil || cur.Key() != "main" {
		t.Fatalf("Forget = %+v, %v; want main", cur, err)
	}
	if got := h.Threads().Current().Key(); got != "main" {
		t.Errorf("the current project = %q, want main", got)
	}
	eventually(t, "the forget to end", func() bool { return h.Rec.Count("forget:done") == 1 })
}

func TestForgetHidesTheProjectAtOnce(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	live, err := h.StartThread("live", "")
	if err != nil {
		t.Fatal(err)
	}
	addProject(t, h)
	if _, err := h.Threads().Forget("main"); err != nil {
		t.Fatal(err)
	}
	if listsProject(h, "main") || inList(h.Threads().List(), live.ID) {
		t.Errorf("right after the call: main listed %v, its thread listed %v; want neither", listsProject(h, "main"), inList(h.Threads().List(), live.ID))
	}
	eventually(t, "the forget to end", func() bool { return h.Rec.Count("forget:done") == 1 })
}

func TestForgetIsRefusedForTheOnlyProject(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	live, err := h.StartThread("live", "")
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"main": "main is the only project", "nope": `No project "nope"`} {
		if _, err := h.Threads().Forget(key); err == nil || err.Error() != want {
			t.Errorf("Forget(%q) = %v, want %q", key, err, want)
		}
	}
	if !listsProject(h, "main") || !configHas(t, h, "main") || !inList(h.Threads().List(), live.ID) || !tmuxHas(h, live.ID) {
		t.Error("a refused forget changed the project or its thread")
	}
}

func TestForgetIsRefusedDuringACleanup(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	pushWork(t, s.Worktree)
	addProject(t, h)
	release, done := heldCleanup(t, h, s.ID)

	_, err := h.Threads().Forget("main")
	if want := fmt.Sprintf("Thread %d is being cleaned up; forget the project when that ends", s.N); err == nil || err.Error() != want {
		t.Errorf("Forget = %v, want %q", err, want)
	}
	if !listsProject(h, "main") || !inList(h.Threads().List(), s.ID) {
		t.Error("a refused forget hid the project or its thread")
	}
	release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := h.Threads().ForgetAndWait("main"); err != nil {
		t.Errorf("Forget once the clean-up ended = %v", err)
	}
}

func TestForgetIsRefusedWhileADeleteRuns(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	pushWork(t, s.Worktree)
	addProject(t, h)
	hold := t.TempDir()
	reached, released := filepath.Join(hold, "reached"), filepath.Join(hold, "release")
	gitIn(t, h.Dir, "config", "remote.origin.uploadpack", fmt.Sprintf("touch %s; while [ ! -e %s ]; do sleep 0.05; done; git-upload-pack", reached, released))
	done := make(chan error, 1)
	go func() { done <- h.DeleteThread(s.ID, true) }()
	eventually(t, "the delete held in its clean-up", func() bool { return exists(reached) })

	_, err := h.Threads().Forget("main")
	if want := fmt.Sprintf("Thread %d is being deleted", s.N); err == nil || err.Error() != want {
		t.Errorf("Forget = %v, want %q", err, want)
	}
	if !listsProject(h, "main") {
		t.Error("a refused forget hid the project")
	}
	if err := os.WriteFile(released, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestForgetClosesTheProjectsShells(t *testing.T) {
	t.Parallel()
	h := shellHarness(t)
	gone, err := h.ShellNew("")
	if err != nil {
		t.Fatal(err)
	}
	other := addProject(t, h)
	if _, err := h.SwitchProject(other); err != nil {
		t.Fatal(err)
	}
	kept, err := h.ShellNew("")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := h.Threads().ForgetAndWait("main"); err != nil {
		t.Fatal(err)
	}
	if tmuxHas(h, gone.ID) {
		t.Error("the forgotten project's shell still runs")
	}
	if !tmuxHas(h, kept.ID) {
		t.Error("the other project's shell stopped")
	}
}

// Not parallel: it puts a fake tmux on the process PATH.
func TestForgetRefusesANewThreadInTheProject(t *testing.T) {
	h := newHarness(t)
	live, err := h.StartThread("live", "")
	if err != nil {
		t.Fatal(err)
	}
	proj := h.Threads().Current()
	other := addProject(t, h)
	if _, err := h.SwitchProject(other); err != nil {
		t.Fatal(err)
	}
	outside, err := h.StartThread("outside", "")
	if err != nil {
		t.Fatal(err)
	}
	tmux := newFakeTmux(t)
	tmux.fail(t, "held-kill", true)
	if _, err := h.Threads().Forget("main"); err != nil {
		t.Fatal(err)
	}
	// The forget now stops its thread, which holds the lock a start that runs before it returns waits for.
	eventually(t, "the forget held in the stop of its thread", tmux.killWaits)

	want := "Project main is being forgotten"
	if _, _, err := h.Threads().CreateIssue(proj, "#3 later", "", 3, project.Action{Name: "Work"}, nil, "", threads.StartOptions{Later: true}); err == nil || err.Error() != want {
		t.Errorf("a start that is listed first = %v, want %q", err, want)
	}
	if _, err := h.Threads().CreateChild(context.Background(), threads.ChildOptions{Parent: live.ID, Task: "help", Access: thread.Read, Where: threads.WhereFolder}); err == nil {
		t.Error("the forgotten project's thread started a child")
	}
	// These wait for the stop to end.
	starts := map[string]func() error{
		"a start that runs before it returns": func() error {
			_, err := h.Threads().Create(proj, "now", "", 0, thread.Supervised)
			return err
		},
		"a delegation from another project": func() error {
			_, err := h.Threads().CreateChild(context.Background(), threads.ChildOptions{Parent: outside.ID, Task: "help", Access: thread.Read, Project: "main", Where: threads.WhereFolder})
			return err
		},
	}
	errs := map[string]chan error{}
	for what, start := range starts {
		done := make(chan error, 1)
		errs[what] = done
		go func() { done <- start() }()
	}
	tmux.fail(t, "held-kill", false)
	eventually(t, "the forget to end", func() bool { return h.Rec.Count("forget:done") == 1 })
	for what, err := range errs {
		if err := <-err; !refusedStart(err) {
			t.Errorf("%s = %v, want it refused", what, err)
		}
	}
	if got := h.Threads().ListOf("main"); len(got) != 0 {
		t.Errorf("rows of main after the forget: %+v", got)
	}
}

// refusedStart says whether err refuses a start in the project main, as a forget that runs does and the end of one
// does: a start may come in either.
func refusedStart(err error) bool {
	return err != nil && (err.Error() == "Project main is being forgotten" || strings.HasPrefix(err.Error(), `No project "main"`))
}

// Not parallel: it puts a fake tmux on the process PATH.
func TestForgetRefusesAStartThatArrivesAfterItEnds(t *testing.T) {
	h := newHarness(t)
	startIssueThread(h, t, 3)
	proj := h.Threads().Current()
	addProject(t, h)
	tmux := newFakeTmux(t)
	tmux.fail(t, "held-kill", true)
	if _, err := h.Threads().Forget("main"); err != nil {
		t.Fatal(err)
	}
	waiting := make(chan error, 1)
	go func() {
		_, _, err := h.Threads().CreateIssue(proj, "#3 again", "", 3, project.Action{Name: "Work"}, nil, "", threads.StartOptions{Later: true})
		waiting <- err
	}()
	select {
	case err := <-waiting:
		t.Fatalf("the start of the issue did not wait for the delete of its thread: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	tmux.fail(t, "held-kill", false)
	eventually(t, "the forget to end", func() bool { return h.Rec.Count("forget:done") == 1 })
	if err := <-waiting; !refusedStart(err) {
		t.Errorf("the start that waited for the delete = %v, want it refused", err)
	}

	gone := `No project "main"`

	if _, err := h.Threads().Create(proj, "now", "", 0, thread.Supervised); err == nil || err.Error() != gone {
		t.Errorf("a start that runs before it returns = %v, want %q", err, gone)
	}
	if _, _, err := h.Threads().CreateIssue(proj, "#4 later", "", 4, project.Action{Name: "Work"}, nil, "", threads.StartOptions{Later: true}); err == nil || err.Error() != gone {
		t.Errorf("a start that is listed first = %v, want %q", err, gone)
	}
	if got := h.Threads().ListOf("main"); len(got) != 0 || listsProject(h, "main") {
		t.Errorf("after the forget: rows of main %+v, main listed %v; want neither", got, listsProject(h, "main"))
	}
}

// Not parallel: it puts a fake tmux on the process PATH.
func TestForgetThatFailsBringsTheProjectBack(t *testing.T) {
	h := newHarness(t)
	live, err := h.StartThread("live", "")
	if err != nil {
		t.Fatal(err)
	}
	addProject(t, h)
	tmux := newFakeTmux(t)
	tmux.slowKill(t, "20")
	done := make(chan error, 1)
	go func() {
		_, err := h.Threads().ForgetAndWait("main")
		done <- err
	}()
	eventually(t, "the forget held in the stop of its thread", tmux.killWaits)
	if listsProject(h, "main") || inList(h.Threads().List(), live.ID) {
		t.Fatalf("while the forget runs: main listed %v, its thread listed %v; want neither", listsProject(h, "main"), inList(h.Threads().List(), live.ID))
	}

	tmux.releaseKill(t)
	if err := <-done; err == nil {
		t.Fatal("the forget went through, though the stop of its thread failed")
	}
	if got := told(h, "forget:refused", "project"); !slices.Equal(got, []string{"main"}) {
		t.Errorf("forget:refused for %q, want main once", got)
	}
	if n := h.Rec.Count("forget:done"); n != 0 {
		t.Errorf("forget:done sent %d times for a refused forget", n)
	}
	if !listsProject(h, "main") || !configHas(t, h, "main") {
		t.Errorf("after the refusal: main listed %v, in the config %v; want both", listsProject(h, "main"), configHas(t, h, "main"))
	}
	if !inList(h.Threads().List(), live.ID) || !tmuxHas(h, live.ID) {
		t.Errorf("after the refusal the thread is listed %v, runs %v; want both", inList(h.Threads().List(), live.ID), tmuxHas(h, live.ID))
	}
}

func TestForgetStopsAStartThatRuns(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	slowOrigin(t, h, repoFixture(t, h), 3*time.Second)
	addProject(t, h)
	s, err := h.StartIssueLater(7)
	if err != nil {
		t.Fatal(err)
	}
	if s.Start != threads.Starting {
		t.Fatalf("the thread is not starting: %+v", s)
	}

	if _, err := h.Threads().ForgetAndWait("main"); err != nil {
		t.Fatal(err)
	}
	if got := told(h, "delete:done", "id"); !slices.Equal(got, []string{s.ID}) {
		t.Errorf("delete:done for %q, want the start's thread %s", got, s.ID)
	}
	time.Sleep(500 * time.Millisecond)
	if got := h.Threads().ListOf("main"); len(got) != 0 || hasState(t, h, s.ID) || tmuxHas(h, s.ID) {
		t.Errorf("after the forget: rows of main %+v, state file %v, running %v; want none", got, hasState(t, h, s.ID), tmuxHas(h, s.ID))
	}
}

func TestForgetKeepsAnEmptyBranchWhoseWorktreeWent(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	parent := ownerThread(t, h, "Lead")
	child := childOf(t, h, parent, "Builder", threads.WhereWorktree)
	putToSleep(t, h, child.ID)
	if got := cleanupOf(t, h, child); got.Status != "done" {
		t.Fatalf("the child's clean-up at its sleep = %+v, want it done", got)
	}
	addProject(t, h)

	if _, err := h.Threads().ForgetAndWait("main"); err != nil {
		t.Fatal(err)
	}
	if !hasBranch(t, h.Dir, child.Branch) || !hasBranch(t, h.Dir, parent.Branch) {
		t.Errorf("branches: %s; want the project's threads' branches kept", gitIn(t, h.Dir, "branch", "--list"))
	}
}
