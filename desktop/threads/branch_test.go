package threads_test

import (
	"encoding/json"
	"fmt"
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
	ctl "github.com/nednella/orchestrator/internal/control"
	"github.com/nednella/orchestrator/internal/mcp"
)

func threadWithoutIssue(h *apptest.Harness, t *testing.T) threads.Thread {
	t.Helper()
	s, err := h.NewThreadIn("my work", "", "supervised", "project")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// worksIn tells the app, as the agent's hook does, that the thread is working in dir.
func worksIn(h *apptest.Harness, t *testing.T, s threads.Thread, dir string) {
	t.Helper()
	cwd, _ := json.Marshal(map[string]string{"cwd": dir})
	h.Observe(t, s.ID, "Stop", string(cwd))
}

// inToolCall runs do between the PreToolUse and PostToolUse of one of the thread's tool calls in dir.
func inToolCall(h *apptest.Harness, t *testing.T, s threads.Thread, dir string, do func()) {
	t.Helper()
	cwd, _ := json.Marshal(map[string]string{"cwd": dir})
	h.Observe(t, s.ID, "PreToolUse", string(cwd))
	eventually(t, "the tool call", func() bool { got, _ := h.Thread(s.ID); return got.State == "working" })
	do()
	h.Observe(t, s.ID, "PostToolUse", string(cwd))
}

// worktreeThread starts a Supervised thread with no issue in the worktree orchestrator makes for it, on its temporary branch.
func worktreeThread(h *apptest.Harness, t *testing.T) threads.Thread {
	t.Helper()
	s, err := h.NewThreadIn("my work", "", "supervised", "worktree")
	if err != nil {
		t.Fatal(err)
	}
	if s.Branch != tempBranchOf(s.ID) || s.Worktree == "" {
		t.Fatalf("thread = %+v, want it in its worktree on %s", s, tempBranchOf(s.ID))
	}
	return s
}

// ownBranch checks out my-fix in dir with one pushed commit.
func ownBranch(t *testing.T, dir string) {
	t.Helper()
	gitIn(t, dir, "checkout", "-b", "my-fix")
	if err := os.WriteFile(filepath.Join(dir, "fix.txt"), []byte("fix\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "fix.txt")
	gitIn(t, dir, "commit", "-m", "fix")
	gitIn(t, dir, "push", "-u", "origin", "my-fix")
}

func hasPR(h *apptest.Harness, id string) func() bool {
	return func() bool { got, _ := h.Thread(id); return got.PR != nil }
}

func TestPRIsFoundWhenTheTurnEnds(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := worktreeThread(h, t)
	worksIn(h, t, s, s.Worktree)
	time.Sleep(300 * time.Millisecond)
	if got, _ := h.Thread(s.ID); got.PR != nil {
		t.Fatalf("a PR before there is one: %+v", got.PR)
	}

	h.GH.SetPR(prJSON("OPEN", true, "[]", 0, 0))
	worksIn(h, t, s, s.Worktree)
	eventually(t, "the PR the agent opened during the turn", hasPR(h, s.ID))
}

func TestIdleThreadLooksUpItsPROncePerTurn(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := worktreeThread(h, t)
	worksIn(h, t, s, s.Worktree)
	eventually(t, "the lookup of the turn", func() bool { return h.GH.Calls("pr list") > 0 })
	time.Sleep(300 * time.Millisecond)

	before := h.GH.Calls("pr list")
	for range 3 {
		h.Threads().Refresh()
	}
	time.Sleep(300 * time.Millisecond)
	if got := h.GH.Calls("pr list"); got != before {
		t.Errorf("pr lookups after refreshes of an idle thread = %d, want %d", got, before)
	}
}

func TestThreadReportsItsBranch(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	ownBranch(t, h.Dir)
	gitIn(t, h.Dir, "checkout", "main")
	s := threadWithoutIssue(h, t)
	h.GH.SetPR(prJSON("OPEN", true, "[]", 0, 0))

	if resp := h.AskTool(t, ctl.Request{Cmd: "track", Thread: s.ID}); resp.OK {
		t.Error("track without a branch was accepted")
	}
	if resp := h.AskTool(t, ctl.Request{Cmd: "track", Opts: map[string]string{"branch": "my-fix"}}); resp.OK {
		t.Error("track outside a thread was accepted")
	}
	if resp := h.AskTool(t, ctl.Request{Cmd: "track", Thread: s.ID, Opts: map[string]string{"branch": "main"}}); resp.OK {
		t.Error("track of the default branch was accepted")
	}
	resp := h.AskTool(t, ctl.Request{Cmd: "track", Thread: s.ID, Opts: map[string]string{"branch": "my-fix"}})
	if !resp.OK {
		t.Fatalf("track: %s", resp.Error)
	}
	eventually(t, "the PR of the reported branch", hasPR(h, s.ID))
	if got, _ := h.Thread(s.ID); got.Branch != "my-fix" {
		t.Errorf("thread = %+v", got)
	}
}

func TestNoIssueInTheEnvironment(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	s := startIssueThread(h, t, 9)
	env := claudeEnv(t, h, s.ID)
	// Another app's thread that started this one would have given it its own, which the app drops.
	if v, ok := env["ORCHESTRATOR_ISSUE"]; ok {
		t.Errorf("claude was started with ORCHESTRATOR_ISSUE=%s", v)
	}
	if want := filepath.Join(h.State, "control.sock"); env["ORCHESTRATOR_THREAD"] != s.ID || env[mcp.ControlEnv] != want {
		t.Errorf("claude was started with ORCHESTRATOR_THREAD=%s and %s=%s, want %s and %s", env["ORCHESTRATOR_THREAD"], mcp.ControlEnv, env[mcp.ControlEnv], s.ID, want)
	}
}

// promptOf is the system prompt claude was started with.
func promptOf(t *testing.T, args []string) string {
	t.Helper()
	i := slices.Index(args, "--append-system-prompt")
	if i < 0 {
		t.Fatalf("claude has no system prompt: %q", args)
	}
	return strings.Join(args[i+1:], "\n")
}

func TestIssueThreadIsToldItsIssue(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	s := startIssueThread(h, t, 42)
	const told = "This thread works on GitHub issue #42."
	if prompt := promptOf(t, claudeArgs(t, h, s.ID)); !strings.Contains(prompt, told) || strings.Index(prompt, told) < strings.Index(prompt, "Stay on this thread's topic.") {
		t.Errorf("the prompt does not tell the issue after the thread's text: %q", prompt)
	}

	if err := h.SettleThread(s.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the thread to sleep", func() bool {
		ch, err := h.Threads().ChatOf(s.ID)
		return err == nil && !ch.Live
	})
	if err := os.Remove(filepath.Join(h.ClaudeDir(), strings.ReplaceAll(s.ID, "/", "_")+".args")); err != nil {
		t.Fatal(err)
	}
	if _, err := h.WakeThread(s.ID); err != nil {
		t.Fatal(err)
	}
	if prompt := promptOf(t, claudeArgs(t, h, s.ID)); !strings.Contains(prompt, told) {
		t.Errorf("after a wake the prompt does not tell the issue: %q", prompt)
	}

	plain, err := h.StartThread("no issue", "")
	if err != nil {
		t.Fatal(err)
	}
	if prompt := promptOf(t, claudeArgs(t, h, plain.ID)); strings.Contains(prompt, "works on GitHub issue") {
		t.Errorf("a thread with no issue is told of one: %q", prompt)
	}
}

func TestThreadBranchComesFromItsRecord(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(other), "init", other)
	commitIn(t, other, "a.txt")
	gitIn(t, other, "checkout", "-b", "theirs")
	h.GH.SetPRFor("issue-7", "[]")
	h.GH.SetPRFor("theirs", numberedPR(20, "OPEN"))
	h.GH.SetPRFor("my-fix", numberedPR(21, "OPEN"))
	s := issueThread(h, t, 7)

	worksIn(h, t, s, other)
	inToolCall(h, t, s, h.Dir, func() { ownBranch(t, h.Dir) })
	worksIn(h, t, s, h.Dir)
	h.RefreshPRs()
	time.Sleep(300 * time.Millisecond)
	if got, _ := h.Thread(s.ID); got.Branch != "issue-7" || got.PR != nil {
		t.Errorf("row = %+v, want issue-7 and no PR", got)
	}
	if rec, err := bus.ReadState(h.State, s.ID); err != nil || rec.Branch != "issue-7" {
		t.Errorf("state file branch = %q, %v", rec.Branch, err)
	}
	if n := h.GH.Calls("pr list --head theirs") + h.GH.Calls("pr list --head my-fix"); n != 0 {
		t.Errorf("the PRs of branches the thread only ran on were looked up %d times", n)
	}
}

// branchTag is the branch tmux keeps for the thread.
func branchTag(t *testing.T, h *apptest.Harness, id string) string {
	t.Helper()
	out, err := exec.Command("tmux", "-L", h.Socket, "display-message", "-p", "-t", "="+id+":", "#{@orchestrator-branch}").Output()
	if err != nil {
		t.Fatalf("reading the branch tag of %s: %v", id, err)
	}
	return strings.TrimSpace(string(out))
}

func TestTrackMovesTheThreadsBranch(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	gitIn(t, s.Worktree, "checkout", "-b", "issue-7-fix")
	h.GH.SetPRFor("issue-7", "[]")
	h.GH.SetPRFor("issue-7-fix", numberedPR(20, "OPEN"))

	if resp := h.AskTool(t, ctl.Request{Cmd: "track", Thread: s.ID, Opts: map[string]string{"branch": "issue-7-fix"}}); !resp.OK {
		t.Fatalf("track: %s", resp.Error)
	}
	eventually(t, "the PR of the tracked branch", func() bool { got, _ := h.Thread(s.ID); return got.PR != nil && got.PR.Number == 20 })
	if got, _ := h.Thread(s.ID); got.Branch != "issue-7-fix" || got.Worktree != s.Worktree {
		t.Errorf("row = %+v", got)
	}
	if got := branchTag(t, h, s.ID); got != "issue-7-fix" {
		t.Errorf("tag = %q", got)
	}
	if rec, err := bus.ReadState(h.State, s.ID); err != nil || rec.Branch != "issue-7-fix" {
		t.Errorf("state file branch = %q, %v", rec.Branch, err)
	}
	if records := madeRecords(t, h); len(records) != 1 || records[0].Branch != "issue-7-fix" || records[0].Thread != s.ID {
		t.Errorf("records = %+v", records)
	}
}

func TestTrackRefusesAnotherThreadsBranch(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	first := issueThread(h, t, 7)
	second := issueThread(h, t, 8)
	want := fmt.Sprintf("Thread %d works on issue-7", first.N)
	if err := h.Threads().Track(second.ID, "issue-7"); err == nil || err.Error() != want {
		t.Errorf("track of a live thread's branch = %v, want %q", err, want)
	}
	if err := h.SettleThread(first.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.Threads().Track(second.ID, "issue-7"); err == nil || err.Error() != want {
		t.Errorf("track of a settled thread's branch = %v, want %q", err, want)
	}
	if got, _ := h.Thread(second.ID); got.Branch != "issue-8" || branchTag(t, h, second.ID) != "issue-8" {
		t.Errorf("the refused thread = %+v, tag %q", got, branchTag(t, h, second.ID))
	}
}

func TestTrackRefusesAReadThread(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	read, err := h.NewThreadIn("ask", "", "read", "project")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Threads().Track(read.ID, "my-fix"); err == nil || err.Error() != "A Read thread works on no branch" {
		t.Errorf("track = %v", err)
	}
	if got, _ := h.Thread(read.ID); got.Branch != "" || branchTag(t, h, read.ID) != "" {
		t.Errorf("the Read thread = %+v, tag %q", got, branchTag(t, h, read.ID))
	}
}

func TestTrackRefusesABranchCheckedOutInAnotherThreadsWorktree(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	first := issueThread(h, t, 7)
	if err := h.Threads().Track(first.ID, "issue-7-fix"); err != nil {
		t.Fatal(err)
	}
	second := issueThread(h, t, 8)
	want := fmt.Sprintf("Thread %d works on issue-7", first.N)
	if err := h.Threads().Track(second.ID, "issue-7"); err == nil || err.Error() != want {
		t.Errorf("track of the branch in the first thread's worktree = %v, want %q", err, want)
	}
	if got, _ := h.Thread(second.ID); got.Branch != "issue-8" {
		t.Errorf("the refused thread is on %q", got.Branch)
	}
}

func TestCleanupOfABranchTrackedElsewhereLeavesTheMadeWorktree(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	gitIn(t, h.Dir, "branch", "side")
	gitIn(t, h.Dir, "push", "origin", "side")
	if err := h.Threads().Track(s.ID, "side"); err != nil {
		t.Fatal(err)
	}
	h.GH.SetPRFor("side", numberedPR(20, "OPEN"))
	h.RefreshPRs()
	h.GH.SetPRFor("side", numberedPR(20, "MERGED"))
	h.RefreshPRs()
	eventually(t, "the clean-up of side to keep the worktree", func() bool { got, _ := h.Thread(s.ID); return got.Cleanup == "blocked" })
	if got, _ := h.Thread(s.ID); got.CleanupReason != "the worktree "+s.Worktree+" is not on side" {
		t.Errorf("reason = %q", got.CleanupReason)
	}
	if !exists(s.Worktree) || gitIn(t, s.Worktree, "branch", "--show-current") != "issue-7" {
		t.Error("the clean-up of a branch the worktree does not have removed the worktree")
	}
	if records := madeRecords(t, h); len(records) != 1 || records[0].Branch != "issue-7" || records[0].Removed != 0 {
		t.Errorf("records = %+v", records)
	}

	if err := h.Cleanup(s.ID, true); err != nil {
		t.Fatal(err)
	}
	if !cleanedUp(h, s.ID)() || exists(s.Worktree) || gitIn(t, h.Dir, "branch", "--list", "issue-7", "side") == "" {
		t.Errorf("the forced clean-up: worktree there %v, branches %q", exists(s.Worktree), gitIn(t, h.Dir, "branch", "--list", "issue-7", "side"))
	}
}

func TestTrackRefusesABranchNameGitDoesNotTake(t *testing.T) {
	t.Parallel()
	for _, branch := range []string{"fix\tproj/abcd2345", "fix\nproj/abcd2345", "fix\rit", "two words", "@{-1}", "a..b"} {
		t.Run(fmt.Sprintf("%q", branch), func(t *testing.T) {
			h := newHarness(t)
			repoFixture(t, h)
			s := issueThread(h, t, 7)
			if err := h.Threads().Track(s.ID, branch); err == nil {
				t.Fatal("the branch was taken")
			}
			if resp := h.AskTool(t, ctl.Request{Cmd: "track", Thread: s.ID, Opts: map[string]string{"branch": branch}}); resp.OK {
				t.Fatal("the tool took the branch")
			}
			h.Threads().Refresh()
			got, ok := h.Thread(s.ID)
			if !ok || got.Branch != "issue-7" || got.Parent != "" || branchTag(t, h, s.ID) != "issue-7" {
				t.Errorf("the thread after the refusal = %+v, tag %q", got, branchTag(t, h, s.ID))
			}
		})
	}
}

func renameBranch(h *apptest.Harness, t *testing.T, id, name string) ctl.Response {
	t.Helper()
	return h.AskTool(t, ctl.Request{Cmd: "branch", Thread: id, Opts: map[string]string{"name": name}})
}

// keepsItsBranch checks that a refused rename left the thread on branch, in git, the row and the tag.
func keepsItsBranch(h *apptest.Harness, t *testing.T, s threads.Thread, branch string) {
	t.Helper()
	if s.Worktree != "" {
		if got := gitIn(t, s.Worktree, "branch", "--show-current"); got != branch {
			t.Errorf("the worktree is on %q, want %q", got, branch)
		}
	}
	if got, _ := h.Thread(s.ID); got.Branch != branch || branchTag(t, h, s.ID) != branch {
		t.Errorf("the thread = %+v, tag %q, want %s", got, branchTag(t, h, s.ID), branch)
	}
}

func TestBranchRenamesTheTemporaryBranch(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := worktreeThread(h, t)

	if resp := renameBranch(h, t, s.ID, "fix-login"); !resp.OK || resp.Out != "renamed "+s.Branch+" to fix-login" {
		t.Fatalf("branch = %+v", resp)
	}
	if got := worktreesOf(t, h.Dir)["fix-login"]; got != realDir(t, s.Worktree) {
		t.Errorf("git lists fix-login at %q, want %q", got, s.Worktree)
	}
	if got := gitIn(t, h.Dir, "branch", "--list", s.Branch); got != "" {
		t.Errorf("%s is still there: %q", s.Branch, got)
	}
	if got, _ := h.Thread(s.ID); got.Branch != "fix-login" || got.Worktree != s.Worktree {
		t.Errorf("row = %+v", got)
	}
	if got := branchTag(t, h, s.ID); got != "fix-login" {
		t.Errorf("tag = %q", got)
	}
	if rec, err := bus.ReadState(h.State, s.ID); err != nil || rec.Branch != "fix-login" {
		t.Errorf("state file branch = %q, %v", rec.Branch, err)
	}
	if records := madeRecords(t, h); len(records) != 1 || records[0].Branch != "fix-login" || !records[0].NewBranch {
		t.Errorf("records = %+v", records)
	}
}

func TestBranchThatCannotBeRecordedIsRenamedBack(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := worktreeThread(h, t)
	before := madeRecords(t, h)
	// The record of the worktrees cannot be saved while its folder takes no new file.
	records := filepath.Join(h.State, "data", "main")
	if err := os.Chmod(records, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(records, 0o700) })

	if resp := renameBranch(h, t, s.ID, "fix-login"); resp.OK || !strings.HasPrefix(resp.Error, "recording the branch fix-login: ") {
		t.Fatalf("branch = %+v, want the record's error", resp)
	}
	keepsItsBranch(h, t, s, s.Branch)
	if hasBranch(t, h.Dir, "fix-login") {
		t.Error("fix-login is there")
	}
	if after := madeRecords(t, h); !slices.Equal(after, before) {
		t.Errorf("records = %+v, want %+v", after, before)
	}

	if err := os.Chmod(records, 0o700); err != nil {
		t.Fatal(err)
	}
	if resp := renameBranch(h, t, s.ID, "fix-login"); !resp.OK {
		t.Errorf("the second try: %s", resp.Error)
	}
}

func TestBranchFollowsThePRAfterTheRename(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := worktreeThread(h, t)
	h.GH.SetPRFor("fix-login", numberedPR(21, "OPEN"))

	if resp := renameBranch(h, t, s.ID, "fix-login"); !resp.OK {
		t.Fatalf("branch: %s", resp.Error)
	}
	eventually(t, "the PR of the new name", func() bool { got, _ := h.Thread(s.ID); return got.PR != nil && got.PR.Number == 21 })
}

func TestBranchRefusesANameThatIsTaken(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	gitIn(t, h.Dir, "branch", "taken")
	gitIn(t, h.Dir, "update-ref", "refs/remotes/origin/elsewhere", "HEAD")
	s := worktreeThread(h, t)

	for _, name := range []string{"taken", "elsewhere"} {
		if resp := renameBranch(h, t, s.ID, name); resp.OK || resp.Error != "A branch "+name+" exists already" {
			t.Errorf("rename to %s = %+v", name, resp)
		}
	}
	keepsItsBranch(h, t, s, s.Branch)
}

func TestBranchRefusesABranchOnOrigin(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := worktreeThread(h, t)
	gitIn(t, s.Worktree, "push", "origin", s.Branch)

	want := s.Branch + " is on origin; rename it there and track the new name"
	if resp := renameBranch(h, t, s.ID, "fix-login"); resp.OK || resp.Error != want {
		t.Errorf("branch = %+v, want %q", resp, want)
	}
	keepsItsBranch(h, t, s, s.Branch)
}

func TestBranchRefusesABranchTheStartDidNotMake(t *testing.T) {
	t.Parallel()
	t.Run("an issue branch on origin", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		repoFixture(t, h)
		gitIn(t, h.Dir, "branch", "issue-7")
		gitIn(t, h.Dir, "push", "origin", "issue-7")
		s := issueThread(h, t, 7)
		if resp, want := renameBranch(h, t, s.ID, "fix-login"), fmt.Sprintf("Thread %d keeps its issue's branch", s.N); resp.OK || resp.Error != want {
			t.Errorf("branch = %+v, want %q", resp, want)
		}
		keepsItsBranch(h, t, s, "issue-7")
	})
	t.Run("a new issue branch", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		repoFixture(t, h)
		s := issueThread(h, t, 7)
		if resp, want := renameBranch(h, t, s.ID, "fix-login"), fmt.Sprintf("Thread %d keeps its issue's branch", s.N); resp.OK || resp.Error != want {
			t.Errorf("branch = %+v, want %q", resp, want)
		}
		keepsItsBranch(h, t, s, "issue-7")
	})
	t.Run("a branch the thread made by hand", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		repoFixture(t, h)
		s := threadWithoutIssue(h, t)
		gitIn(t, h.Dir, "checkout", "-b", "hand")
		if resp := h.AskTool(t, ctl.Request{Cmd: "track", Thread: s.ID, Opts: map[string]string{"branch": "hand"}}); !resp.OK {
			t.Fatalf("track: %s", resp.Error)
		}
		if resp, want := renameBranch(h, t, s.ID, "fix-login"), "orchestrator did not make hand, so it cannot rename it"; resp.OK || resp.Error != want {
			t.Errorf("branch = %+v, want %q", resp, want)
		}
		keepsItsBranch(h, t, s, "hand")
		if got := gitIn(t, h.Dir, "branch", "--show-current"); got != "hand" {
			t.Errorf("the project folder is on %q", got)
		}
	})
}

func TestBranchRefusesTheDefaultBranchAndBadNames(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := worktreeThread(h, t)
	for name, want := range map[string]string{
		"main": "main is the project's default branch; track the branch your work is on",
		"a..b": `"a..b" is not a branch name git takes`,
	} {
		if resp := renameBranch(h, t, s.ID, name); resp.OK || resp.Error != want {
			t.Errorf("rename to %s = %+v, want %q", name, resp, want)
		}
	}
	keepsItsBranch(h, t, s, s.Branch)
}

func TestBranchRefusesAReadThreadAndAFork(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	read, err := h.NewThreadIn("ask", "", "read", "project")
	if err != nil {
		t.Fatal(err)
	}
	if resp := renameBranch(h, t, read.ID, "fix-login"); resp.OK || resp.Error != "A Read thread works on no branch" {
		t.Errorf("branch of a Read thread = %+v", resp)
	}

	src := worktreeThread(h, t)
	withConversation(t, h, src.ID)
	writeChat(t, h, src.ID, oneReply...)
	fork, err := h.ForkThread(src.ID, "r1b")
	if err != nil {
		t.Fatal(err)
	}
	if resp, want := renameBranch(h, t, fork.ID, "fix-login"), fmt.Sprintf("thread %s is a fork, which works on no branch of its own", fork.ID); resp.OK || resp.Error != want {
		t.Errorf("branch of a fork = %+v, want %q", resp, want)
	}
	keepsItsBranch(h, t, src, src.Branch)
}

func TestBranchRefusedDuringACleanup(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := worktreeThread(h, t)
	pushWork(t, s.Worktree)
	release, done := heldCleanup(t, h, s.ID)

	want := fmt.Sprintf("Thread %d is being cleaned up; rename its branch when that ends", s.N)
	if resp := renameBranch(h, t, s.ID, "fix-login"); resp.OK || resp.Error != want {
		t.Errorf("branch = %+v, want %q", resp, want)
	}
	release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, h.Dir, "branch", "--list", s.Branch); got == "" {
		t.Errorf("%s is gone after the refused rename", s.Branch)
	}
}

func TestBranchToItsOwnNameIsANoOp(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := worktreeThread(h, t)
	before := madeRecords(t, h)

	if resp := renameBranch(h, t, s.ID, s.Branch); !resp.OK {
		t.Fatalf("branch: %s", resp.Error)
	}
	keepsItsBranch(h, t, s, s.Branch)
	if after := madeRecords(t, h); !slices.Equal(after, before) {
		t.Errorf("records = %+v, want %+v", after, before)
	}
}

func TestDeleteKeepsABranchTheThreadTrackedInPlaceOfItsOwn(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := ownerThread(t, h, "Tidy up")
	base := gitIn(t, s.Worktree, "rev-parse", "HEAD")
	// The owner's own branch, unpushed, at the thread's base: the thread moves its worktree onto it and tracks it.
	gitIn(t, h.Dir, "branch", "feature-x", base)
	gitIn(t, s.Worktree, "switch", "feature-x")
	if resp := h.AskTool(t, ctl.Request{Cmd: "track", Thread: s.ID, Opts: map[string]string{"branch": "feature-x"}}); !resp.OK {
		t.Fatalf("track: %s", resp.Error)
	}
	if resp, want := renameBranch(h, t, s.ID, "fix-login"), "orchestrator did not make feature-x, so it cannot rename it"; resp.OK || resp.Error != want {
		t.Errorf("branch = %+v, want %q", resp, want)
	}
	if got := h.DeletePlan(s.ID); got.Worktrees != 1 || got.BranchGoes != "" {
		t.Errorf("DeletePlan = %+v, want one worktree and the branch staying", got)
	}

	if err := h.DeleteThread(s.ID, true); err != nil {
		t.Fatal(err)
	}
	if exists(s.Worktree) {
		t.Error("the worktree is still there")
	}
	if got := gitIn(t, h.Dir, "rev-parse", "refs/heads/feature-x"); got != base {
		t.Errorf("feature-x is at %q, want %s", got, base)
	}
}

func TestDeletePlanKeepsQuietOfAnEmptyBranchThatIsNotTheThreads(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := ownerThread(t, h, "Tidy up")
	// The thread tracks a branch its worktree does not have checked out, so the record still names the one the start cut.
	if resp := h.AskTool(t, ctl.Request{Cmd: "track", Thread: s.ID, Opts: map[string]string{"branch": "feature-y"}}); !resp.OK {
		t.Fatalf("track: %s", resp.Error)
	}
	putToSleep(t, h, s.ID)
	if err := h.Cleanup(s.ID, true); err != nil {
		t.Fatal(err)
	}
	if exists(s.Worktree) {
		t.Fatal("the forced clean-up left the worktree")
	}
	emptyNewBranch(t, h, s.ID, s.Branch)
	if got := h.DeletePlan(s.ID); got.BranchGoes != "" {
		t.Errorf("DeletePlan = %+v, want nothing said of feature-y", got)
	}
}
