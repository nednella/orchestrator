package threads_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nednella/orchestrator/desktop/internal/apptest"
	"github.com/nednella/orchestrator/desktop/threads"
	"github.com/nednella/orchestrator/internal/bus"
	"github.com/nednella/orchestrator/internal/gittest"
)

// panePath is the folder the thread's tmux session started in.
func panePath(t *testing.T, h *apptest.Harness, id string) string {
	t.Helper()
	out, err := exec.Command("tmux", "-L", h.Socket, "display-message", "-p", "-t", "="+id+":", "#{session_path}").Output()
	if err != nil {
		t.Fatalf("reading the folder of %s: %v", id, err)
	}
	return strings.TrimSpace(string(out))
}

// realDir is path with its links resolved.
func realDir(t *testing.T, path string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

// madeRecords are the main project's records of the worktrees orchestrator made.
func madeRecords(t *testing.T, h *apptest.Harness) []threads.Made {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(h.State, "data", "main", "worktrees.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var list []threads.Made
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatal(err)
	}
	return list
}

// worktreesOf are the worktrees git lists for the repo at dir, by branch, their folders with links resolved.
func worktreesOf(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	path := ""
	for line := range strings.Lines(gitIn(t, dir, "worktree", "list", "--porcelain")) {
		line = strings.TrimSpace(line)
		if p, ok := strings.CutPrefix(line, "worktree "); ok {
			path = realDir(t, p)
		}
		if b, ok := strings.CutPrefix(line, "branch refs/heads/"); ok {
			out[b] = path
		}
	}
	return out
}

// systemPrompt is the thread's --append-system-prompt and the arguments after it, as the stand-in claude got them.
func systemPrompt(t *testing.T, h *apptest.Harness, id string) string {
	t.Helper()
	args := claudeArgs(t, h, id)
	i := slices.Index(args, "--append-system-prompt")
	if i < 0 {
		t.Fatalf("args = %q", args)
	}
	return strings.Join(args[i+1:], "\n")
}

func noPromptNames(t *testing.T, h *apptest.Harness, id string, facts ...string) {
	t.Helper()
	got := systemPrompt(t, h, id)
	for _, fact := range facts {
		if strings.Contains(got, fact) {
			t.Errorf("the system prompt names %q:\n%s", fact, got)
		}
	}
}

func TestWriteThreadStartsInAWorktreeOrchestratorMade(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s, err := h.NewThreadIn("Fix the login button", "", "supervised", "")
	if err != nil {
		t.Fatal(err)
	}
	branch := tempBranchOf(s.ID)
	dir := realDir(t, filepath.Join(h.Dir, "trees", branch))
	if got := realDir(t, panePath(t, h, s.ID)); got != dir {
		t.Errorf("the thread runs in %s, want %s", got, dir)
	}
	if got := worktreesOf(t, h.Dir)[branch]; got != dir {
		t.Errorf("git lists the worktree of %s at %q, want %s", branch, got, dir)
	}
	base := gitIn(t, h.Dir, "rev-parse", "origin/main")
	if head := gitIn(t, dir, "rev-parse", "HEAD"); head != base {
		t.Errorf("the worktree is at %s, want origin/main at %s", head, base)
	}
	records := madeRecords(t, h)
	if len(records) != 1 || records[0].Path != dir || records[0].Branch != branch || records[0].Base != "origin/main" || records[0].BaseOid != base || records[0].Thread != s.ID || records[0].Created == 0 || records[0].Removed != 0 {
		t.Errorf("records = %+v", records)
	}
	gitDir := gitIn(t, dir, "rev-parse", "--path-format=absolute", "--git-dir")
	if marker, err := os.ReadFile(filepath.Join(gitDir, "orchestrator-thread")); err != nil || strings.TrimSpace(string(marker)) != s.ID {
		t.Errorf("marker = %q, %v; want %s", marker, err, s.ID)
	}
	if s.Branch != branch || s.Worktree != dir {
		t.Errorf("row branch %q, worktree %q", s.Branch, s.Worktree)
	}
	noPromptNames(t, h, s.ID, branch, dir)
}

func TestNewThreadStartsWhereTheSettingSays(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	unset, err := h.NewThreadIn("Look around", "", "read", "")
	if err != nil {
		t.Fatal(err)
	}
	if dir := realDir(t, filepath.Join(h.Dir, "trees", tempBranchOf(unset.ID))); unset.Branch != tempBranchOf(unset.ID) || unset.Worktree != dir {
		t.Errorf("unset: a Read thread has branch %q, worktree %q; want its own worktree", unset.Branch, unset.Worktree)
	}

	if _, err := h.SetThreadPlace("project"); err != nil {
		t.Fatal(err)
	}
	s, err := h.NewThreadIn("Fix the footer", "", "supervised", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := realDir(t, panePath(t, h, s.ID)); got != realDir(t, h.Dir) {
		t.Errorf("the thread runs in %s, want the project folder", got)
	}
	if trees := worktreesOf(t, h.Dir); len(trees) != 2 {
		t.Errorf("worktrees = %v, want the project's and the first thread's", trees)
	}
	if records := madeRecords(t, h); len(records) != 1 {
		t.Errorf("records = %+v", records)
	}
	if s.Branch != "" || s.Worktree != "" {
		t.Errorf("row branch %q, worktree %q", s.Branch, s.Worktree)
	}

	issue, err := h.StartIssueWith(7, "Work")
	if err != nil {
		t.Fatal(err)
	}
	if issue.Branch != "issue-7" || issue.Worktree == "" {
		t.Errorf("an issue thread under project has branch %q, worktree %q; want its own worktree", issue.Branch, issue.Worktree)
	}
}

func TestIssueThreadGetsTheIssueBranch(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"Work", "Plan"} {
		t.Run(action, func(t *testing.T) {
			h := newHarness(t)
			repoFixture(t, h)
			s, err := h.StartIssueWith(7, action)
			if err != nil {
				t.Fatal(err)
			}
			dir := realDir(t, filepath.Join(h.Dir, "trees", "issue-7"))
			if s.Branch != "issue-7" || s.Worktree != dir {
				t.Errorf("%s thread (%s): branch %q, worktree %q", action, s.Access, s.Branch, s.Worktree)
			}
			if got := realDir(t, panePath(t, h, s.ID)); got != dir {
				t.Errorf("the thread runs in %s, want %s", got, dir)
			}
			if got := worktreesOf(t, h.Dir)["issue-7"]; got != dir {
				t.Errorf("git lists issue-7 at %q", got)
			}
			noPromptNames(t, h, s.ID, "issue-7", dir)
		})
	}
}

func tempBranchOf(id string) string {
	return "thread-" + id[strings.LastIndex(id, "/")+1:]
}

func TestOwnersThreadStartsOnATemporaryBranch(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	first, err := h.NewThreadIn("Fix the login button!", "", "supervised", "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := h.NewThreadIn("Fix the login button!", "", "full", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []threads.Thread{first, second} {
		branch := tempBranchOf(s.ID)
		if want := realDir(t, filepath.Join(h.Dir, "trees", branch)); s.Branch != branch || s.Worktree != want {
			t.Errorf("thread %s: branch %q, worktree %q; want %s, %s", s.ID, s.Branch, s.Worktree, branch, want)
		}
	}
	if first.Branch == second.Branch {
		t.Errorf("both threads are on %q", first.Branch)
	}
}

func TestDelegatedWorktreeChildKeepsItsTitleBranch(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	parent, err := h.NewThreadIn("Lead", "", "supervised", "")
	if err != nil {
		t.Fatal(err)
	}
	child := childOf(t, h, parent, "Fix the login button", "worktree")
	if child.Branch != "fix-the-login-button" {
		t.Errorf("the child's branch = %q", child.Branch)
	}
}

func TestSetupCommandRunsInTheNewWorktreeWithItsPlaceholders(t *testing.T) {
	t.Parallel()
	got := filepath.Join(t.TempDir(), "placeholders")
	h := apptest.NewWith(t, apptest.Options{SetupCommand: "printf '%s\\n' {branch} {worktree} {dir} {base} \"$(pwd -P)\" > " + got})
	repoFixture(t, h)
	s, err := h.NewThreadIn("Tidy up", "", "supervised", "")
	if err != nil {
		t.Fatal(err)
	}
	tree := realDir(t, filepath.Join(h.Dir, "trees", tempBranchOf(s.ID)))
	eventually(t, "the command to run", func() bool { return exists(got) })
	data, err := os.ReadFile(got)
	if want := strings.Join([]string{tempBranchOf(s.ID), tree, h.Dir, "origin/main", tree}, "\n") + "\n"; err != nil || string(data) != want {
		t.Errorf("the command got %q, %v; want %q", data, err, want)
	}
	if s.Worktree != tree {
		t.Errorf("worktree %q, want %s", s.Worktree, tree)
	}
	eventually(t, "the set-up to end well", func() bool {
		row, _ := h.Thread(s.ID)
		return row.Setup == ""
	})
}

func TestFailedSetupCommandKeepsItsTerminalAndStopsNothing(t *testing.T) {
	t.Parallel()
	h := apptest.NewWith(t, apptest.Options{SetupCommand: "echo no room on the disk >&2; exit 3"})
	repoFixture(t, h)
	s, err := h.NewThreadIn("Tidy up", "", "supervised", "")
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the set-up to fail", func() bool {
		row, _ := h.Thread(s.ID)
		return row.Setup == threads.SetupFailed
	})
	row, _ := h.Thread(s.ID)
	if row.SetupExit != 3 || row.Start != "" || row.State == "settled" || row.Worktree == "" {
		t.Errorf("the row = %+v, want the thread running with the set-up failed with code 3", row)
	}
	if !slices.ContainsFunc(h.Threads().Shells(), func(sh threads.Shell) bool { return sh.ID == row.SetupShell }) {
		t.Errorf("the terminal %q of the set-up is not open: %+v", row.SetupShell, h.Threads().Shells())
	}
}

func TestSetupCommandThatEndsWellLeavesNoLine(t *testing.T) {
	t.Parallel()
	h := apptest.NewWith(t, apptest.Options{SetupCommand: "echo all done"})
	repoFixture(t, h)
	s, err := h.NewThreadIn("Tidy up", "", "supervised", "")
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the set-up to end", func() bool {
		row, _ := h.Thread(s.ID)
		return row.Setup == ""
	})
	h.Threads().Refresh()
	if shells := h.Threads().Shells(); len(shells) != 0 {
		t.Errorf("shells = %+v", shells)
	}
}

func TestDeleteStopsASetupCommandThatRuns(t *testing.T) {
	t.Parallel()
	h := apptest.NewWith(t, apptest.Options{SetupCommand: "sleep 60"})
	repoFixture(t, h)
	s, err := h.NewThreadIn("Tidy up", "", "supervised", "")
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the set-up to run", func() bool {
		row, _ := h.Thread(s.ID)
		return row.Setup == threads.SetupRunning && row.SetupShell != ""
	})
	row, _ := h.Thread(s.ID)
	if err := h.Threads().DeleteAndWait(s.ID, true); err != nil {
		t.Fatal(err)
	}
	if rows := h.Threads().List(); len(rows) != 0 {
		t.Errorf("rows = %+v", rows)
	}
	if shells := h.Threads().Shells(); len(shells) != 0 {
		t.Errorf("the set-up terminal %s is still open: %+v", row.SetupShell, shells)
	}
	if exists(row.Worktree) {
		t.Errorf("the worktree %s is still there", row.Worktree)
	}
}

// failedStartInAProjectWithAHumanTree starts a thread whose agent cannot start, in a project that has a worktree of the
// owner's, and returns the failed row and that worktree.
func failedStartInAProjectWithAHumanTree(t *testing.T, h *apptest.Harness) (threads.Thread, string) {
	t.Helper()
	repoFixture(t, h)
	human := filepath.Join(h.Dir, "trees", "human")
	gitIn(t, h.Dir, "worktree", "add", "-b", "human", human)
	if err := os.WriteFile(filepath.Join(human, "notes.txt"), []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	newFakeTmux(t).fail(t, "new", true)
	s, err := h.NewThreadIn("Doomed", "", "supervised", "")
	if err == nil || !strings.Contains(err.Error(), "no room for a session") {
		t.Fatalf("start = %v", err)
	}
	return s, human
}

func humanTreeIsUntouched(t *testing.T, h *apptest.Harness, human string) {
	t.Helper()
	if data, err := os.ReadFile(filepath.Join(human, "notes.txt")); err != nil || string(data) != "mine\n" {
		t.Errorf("the human's worktree lost its file: %q, %v", data, err)
	}
	if got := worktreesOf(t, h.Dir)["human"]; got != realDir(t, human) {
		t.Errorf("git lists the human's worktree at %q", got)
	}
	if !exists(filepath.Join(h.Dir, "README")) || !exists(filepath.Join(h.Dir, ".git")) {
		t.Error("the project folder lost its files")
	}
}

// Not parallel: it puts a fake tmux on the process PATH.
func TestFailedStartKeepsItsWorktreeRecordedAndDeleteWithTheBoxRemovesOnlyThat(t *testing.T) {
	h := newHarness(t)
	s, human := failedStartInAProjectWithAHumanTree(t, h)
	tree := filepath.Join(h.Dir, "trees", tempBranchOf(s.ID))
	if !exists(tree) || worktreesOf(t, h.Dir)[tempBranchOf(s.ID)] == "" {
		t.Error("the worktree of the failed start is gone, which a retry needs")
	}
	if records := madeRecords(t, h); len(records) != 1 || records[0].Branch != tempBranchOf(s.ID) || records[0].Removed != 0 || s.Worktree == "" {
		t.Errorf("records = %+v, row worktree %q, want one live record", records, s.Worktree)
	}
	if err := h.Threads().Delete(s.ID, true); err != nil {
		t.Fatal(err)
	}
	if exists(tree) {
		t.Error("the worktree of the deleted start is still there")
	}
	if _, listed := worktreesOf(t, h.Dir)[tempBranchOf(s.ID)]; listed {
		t.Error("git still lists the worktree of the deleted start")
	}
	if records := madeRecords(t, h); len(records) != 0 {
		t.Errorf("records = %+v, want none once the thread is gone", records)
	}
	humanTreeIsUntouched(t, h, human)
}

// Not parallel: it puts a fake tmux on the process PATH.
func TestDeleteWithTheBoxRefusesAFailedStartWhoseWorktreeHasChanges(t *testing.T) {
	h := newHarness(t)
	s, human := failedStartInAProjectWithAHumanTree(t, h)
	tree := filepath.Join(h.Dir, "trees", tempBranchOf(s.ID))
	if err := os.WriteFile(filepath.Join(tree, "work.txt"), []byte("work\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := h.Threads().Delete(s.ID, true)
	if err == nil || !strings.Contains(err.Error(), "keeps its worktree") {
		t.Fatalf("delete = %v, want a refusal that names the worktree", err)
	}
	if row, ok := h.Thread(s.ID); !ok || row.Start != threads.StartFailed {
		t.Errorf("the row after a refused delete = %+v, %v; want the failed start still listed", row, ok)
	}
	if !exists(filepath.Join(tree, "work.txt")) {
		t.Error("the refused delete took the worktree's file")
	}
	if err := h.Threads().Delete(s.ID, false); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(tree, "work.txt")) {
		t.Error("the delete without the box took the worktree")
	}
	if records := madeRecords(t, h); len(records) != 0 {
		t.Errorf("records = %+v, want none once the thread is gone", records)
	}
	humanTreeIsUntouched(t, h, human)
}

func TestExistingBranchIsCheckedOutNotReset(t *testing.T) {
	t.Parallel()
	for _, where := range []string{"local", "only on origin"} {
		t.Run(where, func(t *testing.T) {
			h := newHarness(t)
			repoFixture(t, h)
			elsewhere := filepath.Join(t.TempDir(), "issue-7")
			gitIn(t, h.Dir, "worktree", "add", "-b", "issue-7", elsewhere)
			pushWork(t, elsewhere)
			gitIn(t, h.Dir, "worktree", "remove", elsewhere)
			head := gitIn(t, h.Dir, "rev-parse", "issue-7")
			if where == "only on origin" {
				gitIn(t, h.Dir, "branch", "-D", "issue-7")
			}

			s, err := h.StartIssue(7)
			if err != nil {
				t.Fatal(err)
			}
			dir := realDir(t, filepath.Join(h.Dir, "trees", "issue-7"))
			if got := gitIn(t, dir, "rev-parse", "HEAD"); got != head || got == gitIn(t, h.Dir, "rev-parse", "origin/main") {
				t.Errorf("the worktree is at %s, want the branch's own commit %s", got, head)
			}
			if got := gitIn(t, dir, "branch", "--show-current"); got != "issue-7" || !exists(filepath.Join(dir, "work.txt")) {
				t.Errorf("the worktree is on %q; work.txt there: %v", got, exists(filepath.Join(dir, "work.txt")))
			}
			if records := madeRecords(t, h); len(records) != 1 || records[0].Path != dir || s.Worktree != dir {
				t.Errorf("records = %+v, row worktree %q", records, s.Worktree)
			}
		})
	}
}

func TestBranchOfAnotherThreadIsRefused(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	other, err := h.NewThreadIn("Issue 7", "", "supervised", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Threads().Track(other.ID, "issue-7"); err != nil {
		t.Fatal(err)
	}
	if err := h.SettleThread(other.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.StartIssue(7); err == nil || err.Error() != fmt.Sprintf("Thread %d works on issue-7", other.N) {
		t.Errorf("start = %v", err)
	}
	if records := madeRecords(t, h); len(records) != 1 {
		t.Errorf("records = %+v", records)
	}
}

func TestBranchCheckedOutByAHumanRunsThereUnrecorded(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	human := filepath.Join(h.Dir, "trees", "issue-7")
	gitIn(t, h.Dir, "worktree", "add", "-b", "issue-7", human)

	s, err := h.StartIssue(7)
	if err != nil {
		t.Fatal(err)
	}
	if got := realDir(t, panePath(t, h, s.ID)); got != realDir(t, human) {
		t.Errorf("the thread runs in %s, want the human's worktree %s", got, human)
	}
	if records := madeRecords(t, h); len(records) != 0 {
		t.Errorf("records = %+v", records)
	}
	if s.Branch != "issue-7" || s.Worktree != "" {
		t.Errorf("row branch %q, worktree %q", s.Branch, s.Worktree)
	}
}

func TestNotAGitRepoRunsInTheProjectFolder(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	s, err := h.NewThreadIn("Write it", "", "supervised", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := realDir(t, panePath(t, h, s.ID)); got != realDir(t, h.Dir) {
		t.Errorf("the thread runs in %s, want the project folder", got)
	}
	if s.Branch != "" || s.Worktree != "" || exists(filepath.Join(h.Dir, "trees")) || len(madeRecords(t, h)) != 0 {
		t.Errorf("row branch %q, worktree %q; records %+v", s.Branch, s.Worktree, madeRecords(t, h))
	}
}

func TestForkStartsInTheSourcesWorktree(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	src, err := h.NewThreadIn("Source", "", "supervised", "")
	if err != nil {
		t.Fatal(err)
	}
	withConversation(t, h, src.ID)
	writeChat(t, h, src.ID, oneReply...)

	fork, err := h.ForkThread(src.ID, "r1b")
	if err != nil {
		t.Fatal(err)
	}
	if got := realDir(t, panePath(t, h, fork.ID)); got != src.Worktree {
		t.Errorf("the fork runs in %s, want the source's worktree %s", got, src.Worktree)
	}
	if fork.Branch != "" || fork.Worktree != "" {
		t.Errorf("fork branch %q, worktree %q", fork.Branch, fork.Worktree)
	}
	if trees, records := worktreesOf(t, h.Dir), madeRecords(t, h); len(trees) != 2 || len(records) != 1 {
		t.Errorf("worktrees %v, records %+v", trees, records)
	}
}

func TestWorktreeKeepsAfterARestart(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	live := issueThread(h, t, 7)
	settled, err := h.NewThreadIn("Settle me", "", "supervised", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.SettleThread(settled.ID); err != nil {
		t.Fatal(err)
	}

	fresh := h.Restart(t)
	for _, want := range []threads.Thread{live, settled} {
		got, ok := fresh.Thread(want.ID)
		if !ok || got.Branch != want.Branch || got.Worktree != want.Worktree || got.Branch == "" || got.Worktree == "" {
			t.Errorf("after a restart %s has branch %q, worktree %q; want %q, %q", want.ID, got.Branch, got.Worktree, want.Branch, want.Worktree)
		}
	}
	if rec, err := bus.ReadState(h.State, settled.ID); err != nil || rec.Branch != tempBranchOf(settled.ID) {
		t.Errorf("the settled thread's state file has branch %q, %v", rec.Branch, err)
	}
}

func TestWorktreesStayOutOfTheOwnersGitStatus(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	exclude := filepath.Join(h.Dir, ".git", "info", "exclude")
	before, err := os.ReadFile(exclude)
	if err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"One", "Two"} {
		if _, err := h.NewThreadIn(title, "", "supervised", ""); err != nil {
			t.Fatal(err)
		}
	}
	if got := gitIn(t, h.Dir, "status", "--porcelain"); got != "" {
		t.Errorf("git status in the project folder = %q", got)
	}
	data, err := os.ReadFile(exclude)
	if err != nil {
		t.Fatal(err)
	}
	if want := string(before) + "/trees/\n"; string(data) != want {
		t.Errorf("exclude = %q, want %q", data, want)
	}
	if exists(filepath.Join(h.Dir, ".gitignore")) {
		t.Error("orchestrator wrote a .gitignore")
	}
}

func TestBranchPushedFromAnotherCloneIsFetched(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	origin := repoFixture(t, h)
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(other), "clone", "--quiet", origin, other)
	gitIn(t, other, "switch", "--quiet", "-c", "issue-7")
	pushWork(t, other)
	head := gitIn(t, other, "rev-parse", "HEAD")

	s, err := h.StartIssue(7)
	if err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, s.Worktree, "rev-parse", "HEAD"); got != head {
		t.Errorf("the worktree is at %s, want the pushed commit %s", got, head)
	}
	if got := gitIn(t, s.Worktree, "rev-parse", "--abbrev-ref", "@{upstream}"); got != "origin/issue-7" {
		t.Errorf("the branch tracks %q", got)
	}
}

// Not parallel: it sets the process environment, as a git hook and git rebase --exec do.
func TestGitDirOfTheTestRunIsLeftAlone(t *testing.T) {
	outer := t.TempDir()
	gitIn(t, outer, "init")
	gitIn(t, outer, "commit", "--allow-empty", "-m", "first")
	t.Cleanup(gittest.Unchanged(t, outer))
	t.Setenv("GIT_DIR", filepath.Join(outer, ".git"))
	t.Setenv("GIT_WORK_TREE", outer)

	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	if got := worktreesOf(t, h.Dir)["issue-7"]; got != realDir(t, s.Worktree) {
		t.Errorf("the project lists issue-7 at %q, want %s", got, s.Worktree)
	}
	cleanedUpAfterAMerge(t, h, s)
}

// cleanedUpAfterAMerge pushes the thread's work, merges its PR and waits for the clean-up to remove its worktree.
func cleanedUpAfterAMerge(t *testing.T, h *apptest.Harness, s threads.Thread) {
	t.Helper()
	pushWork(t, s.Worktree)
	openThenMerge(h)
	eventually(t, "the clean-up", cleanedUp(h, s.ID))
	if exists(s.Worktree) {
		t.Fatalf("the clean-up left the worktree %s", s.Worktree)
	}
}

// assertNotWoken checks that the thread stayed settled with no tmux session, and that the worktree records are still
// before.
func assertNotWoken(t *testing.T, h *apptest.Harness, s threads.Thread, before []threads.Made) {
	t.Helper()
	if after := madeRecords(t, h); !slices.Equal(after, before) {
		t.Errorf("records = %+v, want them unchanged %+v", after, before)
	}
	if out, _ := exec.Command("tmux", "-L", h.Socket, "list-sessions").CombinedOutput(); strings.Contains(string(out), s.ID) {
		t.Errorf("a tmux session runs:\n%s", out)
	}
	if got, _ := h.Thread(s.ID); got.State != "settled" {
		t.Errorf("the thread is %q, want settled", got.State)
	}
}

func TestWakeRestoresTheWorktree(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	if _, err := h.ChatSend(s.ID, "hi"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the first turn's end", func() bool { return turnEnds(h, s.ID) == 1 })
	h.Observe(t, s.ID, "Stop", fmt.Sprintf(`{"session_id":"fake-session","transcript_path":%q}`, writtenTranscript(t)))
	cleanedUpAfterAMerge(t, h, s)
	head := gitIn(t, h.Dir, "rev-parse", "issue-7")

	if _, err := h.ChatSend(s.ID, "again"); err != nil {
		t.Fatal(err)
	}
	wt := s.Worktree
	if !exists(wt) || realDir(t, wt) != wt {
		t.Fatalf("the worktree is not back at %s", wt)
	}
	if got := gitIn(t, wt, "branch", "--show-current"); got != "issue-7" {
		t.Errorf("the worktree is on %q, want issue-7", got)
	}
	if got := gitIn(t, wt, "rev-parse", "HEAD"); got != head || !exists(filepath.Join(wt, "work.txt")) {
		t.Errorf("the worktree is at %s, want the pushed commit %s; work.txt there: %v", got, head, exists(filepath.Join(wt, "work.txt")))
	}
	if got := worktreesOf(t, h.Dir)["issue-7"]; got != wt {
		t.Errorf("git lists issue-7 at %q, want %s", got, wt)
	}
	if got := realDir(t, panePath(t, h, s.ID)); got != wt {
		t.Errorf("the woken thread runs in %s, want %s", got, wt)
	}
	eventually(t, "claude resuming the conversation", resumes(t, h, s.ID, "fake-session"))
	if records := madeRecords(t, h); len(records) != 1 || records[0].Path != wt || records[0].Branch != "issue-7" || records[0].Removed != 0 {
		t.Errorf("records = %+v", records)
	}
	gitDir := gitIn(t, wt, "rev-parse", "--path-format=absolute", "--git-dir")
	if marker, err := os.ReadFile(filepath.Join(gitDir, "orchestrator-thread")); err != nil || strings.TrimSpace(string(marker)) != s.ID {
		t.Errorf("marker = %q, %v; want %s", marker, err, s.ID)
	}
	if got, _ := h.Thread(s.ID); got.Worktree != wt || got.Branch != "issue-7" {
		t.Errorf("row worktree %q, branch %q", got.Worktree, got.Branch)
	}
}

func TestWakeThatRestoresTheWorktreeRunsTheSetUpCommand(t *testing.T) {
	t.Parallel()
	runs := filepath.Join(t.TempDir(), "runs")
	h := apptest.NewWith(t, apptest.Options{SetupCommand: fmt.Sprintf("echo {worktree} >> %q", runs)})
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	setupRuns := func() []string {
		data, _ := os.ReadFile(runs)
		return strings.Fields(string(data))
	}
	eventually(t, "the set-up at the start", func() bool { return len(setupRuns()) == 1 })

	putToSleep(t, h, s.ID)
	if _, err := h.WakeThread(s.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	if got := setupRuns(); len(got) != 1 {
		t.Errorf("set-up runs = %q, want none at a wake into the worktree that is still there", got)
	}

	cleanedUpAfterAMerge(t, h, s)
	if _, err := h.WakeThread(s.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the set-up in the restored worktree", func() bool { return len(setupRuns()) == 2 })
	if got := setupRuns()[1]; realDir(t, got) != realDir(t, s.Worktree) {
		t.Errorf("the set-up ran in %s, want the restored worktree %s", got, s.Worktree)
	}
}

// The next wake finds the restored worktree there and takes it for one that is set up.
func TestAWakeThatFailsAfterItRestoredTheWorktreeRunsTheSetUpCommand(t *testing.T) {
	t.Parallel()
	runs := filepath.Join(t.TempDir(), "runs")
	h := apptest.NewWith(t, apptest.Options{SetupCommand: fmt.Sprintf("echo {worktree} >> %q", runs)})
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	setupRuns := func() int {
		data, _ := os.ReadFile(runs)
		return len(strings.Fields(string(data)))
	}
	eventually(t, "the set-up at the start", func() bool { return setupRuns() == 1 })
	putToSleep(t, h, s.ID)
	cleanedUpAfterAMerge(t, h, s)

	_, tools := startFiles(h, s.ID)
	if err := os.Mkdir(tools, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := h.WakeThread(s.ID); err == nil {
		t.Fatal("the thread woke with no MCP config")
	}
	eventually(t, "the set-up in the restored worktree", func() bool { return setupRuns() == 2 })
	if _, err := h.WakeThread(s.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	if got := setupRuns(); got != 2 {
		t.Errorf("the set-up ran %d times, want once at the start and once in the restored worktree", got)
	}
}

func TestWakeRestoresFromOriginWhenTheLocalBranchIsGone(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	cleanedUpAfterAMerge(t, h, s)
	gitIn(t, h.Dir, "branch", "-D", "issue-7")
	head := gitIn(t, h.Dir, "rev-parse", "origin/issue-7")

	if _, err := h.WakeThread(s.ID); err != nil {
		t.Fatal(err)
	}
	wt := s.Worktree
	if got := gitIn(t, wt, "branch", "--show-current"); got != "issue-7" {
		t.Errorf("the worktree is on %q, want issue-7", got)
	}
	if got := gitIn(t, wt, "rev-parse", "HEAD"); got != head {
		t.Errorf("the worktree is at %s, want origin's %s", got, head)
	}
	if got := gitIn(t, wt, "rev-parse", "--abbrev-ref", "@{upstream}"); got != "origin/issue-7" {
		t.Errorf("the branch tracks %q", got)
	}
	if got := realDir(t, panePath(t, h, s.ID)); got != wt {
		t.Errorf("the woken thread runs in %s, want %s", got, wt)
	}
}

func TestWakeFailsWhenTheBranchIsGone(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	cleanedUpAfterAMerge(t, h, s)
	gitIn(t, h.Dir, "branch", "-D", "issue-7")
	gitIn(t, h.Dir, "push", "--quiet", "origin", "--delete", "issue-7")

	before := madeRecords(t, h)
	_, err := h.WakeThread(s.ID)
	if want := fmt.Sprintf("issue-7 is gone, so thread %d cannot get its worktree back", s.N); err == nil || err.Error() != want {
		t.Errorf("wake = %v, want %q", err, want)
	}
	assertNotWoken(t, h, s, before)
	if exists(s.Worktree) {
		t.Error("a folder is at the worktree's path")
	}
}

func TestWakeFailsWhenTheBranchIsCheckedOutElsewhere(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	cleanedUpAfterAMerge(t, h, s)
	elsewhere := filepath.Join(t.TempDir(), "mine")
	gitIn(t, h.Dir, "worktree", "add", "--quiet", elsewhere, "issue-7")

	before := madeRecords(t, h)
	_, err := h.WakeThread(s.ID)
	if err == nil || !strings.Contains(err.Error(), realDir(t, elsewhere)) || !strings.Contains(err.Error(), "issue-7") {
		t.Errorf("wake = %v, want an error naming issue-7 and %s", err, realDir(t, elsewhere))
	}
	assertNotWoken(t, h, s, before)
	if exists(s.Worktree) {
		t.Error("a folder is at the worktree's path")
	}
	if got := worktreesOf(t, h.Dir)["issue-7"]; got != realDir(t, elsewhere) || !exists(filepath.Join(elsewhere, "work.txt")) {
		t.Errorf("git lists issue-7 at %q; the other worktree has work.txt: %v", got, exists(filepath.Join(elsewhere, "work.txt")))
	}
}

func TestWakeNeverTakesOverAFolderAtThePath(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	cleanedUpAfterAMerge(t, h, s)
	if err := os.MkdirAll(s.Worktree, 0o755); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(s.Worktree, "mine.txt")
	if err := os.WriteFile(mine, []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	before := madeRecords(t, h)
	_, err := h.WakeThread(s.ID)
	if want := s.Worktree + " exists and is not this thread's worktree"; err == nil || err.Error() != want {
		t.Errorf("wake = %v, want %q", err, want)
	}
	assertNotWoken(t, h, s, before)
	if data, err := os.ReadFile(mine); err != nil || string(data) != "mine\n" {
		t.Errorf("the folder lost its file: %q, %v", data, err)
	}
	if entries, _ := os.ReadDir(s.Worktree); len(entries) != 1 {
		t.Errorf("the folder holds %v", entries)
	}
	if _, listed := worktreesOf(t, h.Dir)["issue-7"]; listed {
		t.Error("git lists a worktree on issue-7")
	}
}

func TestRestoredWorktreeIsCleanedUpAgain(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	cleanedUpAfterAMerge(t, h, s)
	if _, err := h.WakeThread(s.ID); err != nil {
		t.Fatal(err)
	}
	if !exists(s.Worktree) {
		t.Fatal("the wake did not restore the worktree")
	}

	if err := h.Cleanup(s.ID, false); err != nil {
		t.Fatal(err)
	}
	if !cleanedUp(h, s.ID)() || exists(s.Worktree) {
		t.Errorf("the second clean-up: row %+v, worktree there %v", func() threads.Thread { got, _ := h.Thread(s.ID); return got }(), exists(s.Worktree))
	}
	if log := h.Cleanups(); len(log) != 2 || log[0].Status != "done" || log[1].Status != "done" {
		t.Errorf("log = %+v", log)
	}
	if gitIn(t, h.Dir, "rev-parse", "origin/issue-7") == "" {
		t.Error("the branch is gone from origin")
	}
}

func TestWakeNeverTakesOverAnotherThreadsWorktree(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	cleanedUpAfterAMerge(t, h, s)
	gitIn(t, h.Dir, "worktree", "add", "--quiet", "-b", "other", s.Worktree, "origin/main")
	marker := filepath.Join(gitIn(t, s.Worktree, "rev-parse", "--path-format=absolute", "--git-dir"), "orchestrator-thread")
	if err := os.WriteFile(marker, []byte("main/aaaaaaaa\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := madeRecords(t, h)

	_, err := h.WakeThread(s.ID)
	if want := s.Worktree + " exists and is not this thread's worktree"; err == nil || err.Error() != want {
		t.Errorf("wake = %v, want %q", err, want)
	}
	assertNotWoken(t, h, s, before)
	if data, err := os.ReadFile(marker); err != nil || string(data) != "main/aaaaaaaa\n" {
		t.Errorf("marker = %q, %v", data, err)
	}
	if got := gitIn(t, s.Worktree, "branch", "--show-current"); got != "other" {
		t.Errorf("the other worktree is on %q", got)
	}
}

func TestRestoreLeavesAnotherStaleWorktreeEntry(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	cleanedUpAfterAMerge(t, h, s)
	unmounted := filepath.Join(t.TempDir(), "unmounted")
	gitIn(t, h.Dir, "worktree", "add", "--quiet", "-b", "unmounted", unmounted)
	if err := os.RemoveAll(unmounted); err != nil {
		t.Fatal(err)
	}

	if _, err := h.WakeThread(s.ID); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, s.Worktree, "branch", "--show-current"); got != "issue-7" {
		t.Errorf("the restored worktree is on %q, want issue-7", got)
	}
	list := gitIn(t, h.Dir, "worktree", "list", "--porcelain")
	if !strings.Contains(list, "branch refs/heads/unmounted\nprunable") {
		t.Errorf("the other stale entry is gone:\n%s", list)
	}
}

func TestWakeRestoresAHandDeletedWorktree(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	pushWork(t, s.Worktree)
	head := gitIn(t, s.Worktree, "rev-parse", "HEAD")
	if err := h.SettleThread(s.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the thread settled", func() bool { got, _ := h.Thread(s.ID); return got.State == "settled" })
	if err := os.RemoveAll(s.Worktree); err != nil {
		t.Fatal(err)
	}
	if list := gitIn(t, h.Dir, "worktree", "list", "--porcelain"); !strings.Contains(list, "branch refs/heads/issue-7\nprunable") {
		t.Fatalf("git does not list the stale entry:\n%s", list)
	}

	if _, err := h.WakeThread(s.ID); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, s.Worktree, "rev-parse", "HEAD"); got != head || gitIn(t, s.Worktree, "branch", "--show-current") != "issue-7" {
		t.Errorf("the worktree is at %s, want issue-7 at %s", got, head)
	}
	if got := worktreesOf(t, h.Dir)["issue-7"]; got != s.Worktree {
		t.Errorf("git lists issue-7 at %q, want %s", got, s.Worktree)
	}
	if list := gitIn(t, h.Dir, "worktree", "list", "--porcelain"); strings.Contains(list, "prunable") {
		t.Errorf("a stale entry is left:\n%s", list)
	}
	if got := realDir(t, panePath(t, h, s.ID)); got != s.Worktree {
		t.Errorf("the woken thread runs in %s, want %s", got, s.Worktree)
	}
}

func TestWakeFailsWhenAStaleEntryHoldsTheBranch(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	cleanedUpAfterAMerge(t, h, s)
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	gitIn(t, h.Dir, "worktree", "add", "--quiet", elsewhere, "issue-7")
	listed := realDir(t, elsewhere)
	if err := os.RemoveAll(elsewhere); err != nil {
		t.Fatal(err)
	}
	before := madeRecords(t, h)

	_, err := h.WakeThread(s.ID)
	if want := "issue-7 is checked out in " + listed + ", which is gone: run git worktree prune"; err == nil || err.Error() != want {
		t.Errorf("wake = %v, want %q", err, want)
	}
	assertNotWoken(t, h, s, before)
	if exists(s.Worktree) {
		t.Error("a folder is at the worktree's path")
	}
	if list := gitIn(t, h.Dir, "worktree", "list", "--porcelain"); !strings.Contains(list, "branch refs/heads/issue-7\nprunable") {
		t.Errorf("the stale entry is gone:\n%s", list)
	}
}

func TestWakeIsRefusedDuringACleanup(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	pushWork(t, s.Worktree)
	if err := h.SettleThread(s.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the thread settled", func() bool { got, _ := h.Thread(s.ID); return got.State == "settled" })
	release, done := heldCleanup(t, h, s.ID)
	before := madeRecords(t, h)

	_, err := h.WakeThread(s.ID)
	if want := fmt.Sprintf("Thread %d is being cleaned up; wake it when that ends", s.N); err == nil || err.Error() != want {
		t.Errorf("wake = %v, want %q", err, want)
	}
	assertNotWoken(t, h, s, before)
	release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !cleanedUp(h, s.ID)() || exists(s.Worktree) {
		t.Errorf("the clean-up did not finish: worktree there %v", exists(s.Worktree))
	}
}

func TestToldMessageWaitsForACleanup(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	pushWork(t, s.Worktree)
	if err := h.SettleThread(s.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the thread settled", func() bool { got, _ := h.Thread(s.ID); return got.State == "settled" })
	release, done := heldCleanup(t, h, s.ID)

	told := make(chan error, 1)
	go func() {
		_, err := h.Threads().Tell(s.ID, threads.Told{From: "main/aaaaaaaa", Text: "Check the tests too"})
		told <- err
	}()
	select {
	case err := <-told:
		t.Fatalf("Tell returned %v during the clean-up, want it to wait for its end", err)
	case <-time.After(500 * time.Millisecond):
	}
	release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-told:
		if err != nil {
			t.Fatalf("Tell after the clean-up = %v, want the thread woken for it", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("Tell did not return once the clean-up ended")
	}
	if got, _ := h.Thread(s.ID); got.State == "settled" {
		t.Error("the thread did not wake for the message")
	}
	if !exists(filepath.Join(s.Worktree, "work.txt")) {
		t.Error("the wake did not put the worktree back")
	}
}

// heldCleanup starts the thread's clean-up and holds it in its plan's first fetch of origin until release is called;
// done gives the clean-up's error once it ends.
func heldCleanup(t *testing.T, h *apptest.Harness, id string) (release func(), done <-chan error) {
	t.Helper()
	hold := t.TempDir()
	reached, released := filepath.Join(hold, "reached"), filepath.Join(hold, "release")
	gitIn(t, h.Dir, "config", "remote.origin.uploadpack", fmt.Sprintf("touch %s; while [ ! -e %s ]; do sleep 0.05; done; git-upload-pack", reached, released))
	result := make(chan error, 1)
	go func() { result <- h.Cleanup(id, false) }()
	eventually(t, "the clean-up held in its plan", func() bool { return exists(reached) })
	return func() {
		if err := os.WriteFile(released, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}, result
}

func TestWokenForkFailsWhenItsFolderIsGone(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	src, err := h.NewThreadIn("Source", "", "supervised", "")
	if err != nil {
		t.Fatal(err)
	}
	withConversation(t, h, src.ID)
	writeChat(t, h, src.ID, oneReply...)
	fork, err := h.ForkThread(src.ID, "r1b")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{fork.ID, src.ID} {
		if err := h.SettleThread(id); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the thread settled", func() bool { got, _ := h.Thread(id); return got.State == "settled" })
	}
	gitIn(t, h.Dir, "worktree", "remove", src.Worktree)
	before := madeRecords(t, h)

	_, err = h.WakeThread(fork.ID)
	if want := src.Worktree + " is gone, so this thread cannot start there"; err == nil || err.Error() != want {
		t.Errorf("wake = %v, want %q", err, want)
	}
	assertNotWoken(t, h, fork, before)
	if exists(src.Worktree) {
		t.Error("a folder is at the source's worktree path")
	}
}

func TestNameOfAClosedSetupTerminalIsNotTheSetupOfThatThreadAnyMore(t *testing.T) {
	t.Parallel()
	h := apptest.NewWith(t, apptest.Options{SetupCommand: "exit 3"})
	repoFixture(t, h)
	s, err := h.NewThreadIn("Tidy up", "", "supervised", "")
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the set-up to fail", func() bool {
		row, _ := h.Thread(s.ID)
		return row.Setup == threads.SetupFailed
	})
	row, _ := h.Thread(s.ID)
	if err := h.Threads().CloseShell(row.SetupShell); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.Thread(s.ID); got.Setup != "" || got.SetupShell != "" {
		t.Errorf("the row still has the closed set-up terminal: %+v", got)
	}
	// The next terminal takes the name the set-up's had.
	own, err := h.Threads().NewShell("")
	if err != nil {
		t.Fatal(err)
	}
	if own != row.SetupShell {
		t.Fatalf("the new shell is %s, want it to reuse %s", own, row.SetupShell)
	}
	time.Sleep(600 * time.Millisecond)
	if got, _ := h.Thread(s.ID); got.Setup != "" {
		t.Errorf("the owner's shell was taken for the set-up: %+v", got)
	}
	if err := h.Threads().DeleteAndWait(s.ID, true); err != nil {
		t.Fatal(err)
	}
	if shells := h.Threads().Shells(); len(shells) != 1 || shells[0].ID != own {
		t.Errorf("the owner's shell did not survive the delete: %+v", shells)
	}
}

func TestOnlyARunningSetupIsExemptAndNotFromTheRewindCheck(t *testing.T) {
	t.Parallel()
	h := apptest.NewWith(t, apptest.Options{SetupCommand: "sleep 60"})
	repoFixture(t, h)
	s, err := h.NewThreadIn("Tidy up", "", "supervised", "")
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the set-up to run", func() bool {
		row, _ := h.Thread(s.ID)
		return row.Setup == threads.SetupRunning
	})
	if _, _, reason := h.Threads().FilesRewind(s.ID); reason != runningReason {
		t.Errorf("rewind reason = %q, want %q: a running set-up may write the files", reason, runningReason)
	}
	if err := h.Threads().DeleteAndWait(s.ID, true); err != nil {
		t.Errorf("a delete with a set-up that runs = %v, want it to stop the set-up and go on", err)
	}
}

func TestRecordSaysTheStartMadeTheBranch(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	if _, err := h.NewThreadIn("Fix the login button", "", "supervised", ""); err != nil {
		t.Fatal(err)
	}
	if records := madeRecords(t, h); len(records) != 1 || !records[0].NewBranch {
		t.Errorf("records = %+v, want one with NewBranch", records)
	}
}

func TestRecordSaysTheStartTookAnExistingBranch(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	origin := repoFixture(t, h)
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(other), "clone", "--quiet", origin, other)
	gitIn(t, other, "switch", "--quiet", "-c", "issue-7")
	pushWork(t, other)

	issueThread(h, t, 7)
	if records := madeRecords(t, h); len(records) != 1 || records[0].NewBranch {
		t.Errorf("records = %+v, want one without NewBranch", records)
	}
}
