package threads_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nednella/orchestrator/desktop/internal/apptest"
	"github.com/nednella/orchestrator/desktop/threads"
)

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestChangesCountCommittedAndUncommittedLines(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := threadWithoutIssue(h, t)
	gitIn(t, h.Dir, "checkout", "-b", "work")
	write(t, h.Dir, "a.txt", "1\n2\n3\n")
	gitIn(t, h.Dir, "add", "a.txt")
	gitIn(t, h.Dir, "commit", "-m", "a")
	write(t, h.Dir, "README", "changed\nmore\n")
	write(t, h.Dir, "untracked.txt", "not counted\n")

	got := h.Threads().Changes(s.ID)
	if want := (threads.Changes{Base: "origin/main", Added: 5, Removed: 1}); got != want {
		t.Errorf("changes = %+v, want %+v", got, want)
	}
}

func TestChangesLeaveOutWhatLandedOnTheDefaultBranchSinceTheBranchStarted(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := threadWithoutIssue(h, t)
	gitIn(t, h.Dir, "checkout", "-b", "work")
	write(t, h.Dir, "mine.txt", "mine\n")
	gitIn(t, h.Dir, "add", "mine.txt")
	gitIn(t, h.Dir, "commit", "-m", "mine")
	gitIn(t, h.Dir, "checkout", "main")
	write(t, h.Dir, "theirs.txt", "1\n2\n3\n4\n")
	gitIn(t, h.Dir, "add", "theirs.txt")
	gitIn(t, h.Dir, "commit", "-m", "theirs")
	gitIn(t, h.Dir, "push", "origin", "main")
	gitIn(t, h.Dir, "checkout", "work")

	got := h.Threads().Changes(s.ID)
	if want := (threads.Changes{Base: "origin/main", Added: 1}); got != want {
		t.Errorf("changes = %+v, want %+v", got, want)
	}
}

func TestChangesCountABinaryFileAsNoLines(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := threadWithoutIssue(h, t)
	gitIn(t, h.Dir, "checkout", "-b", "work")
	write(t, h.Dir, "blob.bin", "a\x00b\x00c")
	gitIn(t, h.Dir, "add", "blob.bin")
	gitIn(t, h.Dir, "commit", "-m", "blob")

	got := h.Threads().Changes(s.ID)
	if want := (threads.Changes{Base: "origin/main"}); got != want {
		t.Errorf("changes = %+v, want %+v", got, want)
	}
}

func TestChangesHaveNoBaseWithoutAnOrigin(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	gitIn(t, h.Dir, "init")
	commitIn(t, h.Dir, "a.txt")
	s := threadWithoutIssue(h, t)

	if got := h.Threads().Changes(s.ID); got != (threads.Changes{}) {
		t.Errorf("changes = %+v, want none", got)
	}
}

func TestChangesHaveNoBaseOutsideARepository(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	s := threadWithoutIssue(h, t)

	if got := h.Threads().Changes(s.ID); got != (threads.Changes{}) {
		t.Errorf("changes = %+v, want none", got)
	}
}

// stackedChild has the issue thread commit three lines, then starts a child of it working where says.
func stackedChild(t *testing.T, h *apptest.Harness, where string) (parent, child threads.Thread, start string) {
	t.Helper()
	repoFixture(t, h)
	parent = issueThread(h, t, 7)
	write(t, parent.Worktree, "parent.txt", "1\n2\n3\n")
	gitIn(t, parent.Worktree, "add", "parent.txt")
	gitIn(t, parent.Worktree, "commit", "-m", "parent")
	start = strings.TrimSpace(gitIn(t, parent.Worktree, "rev-parse", "HEAD"))
	child = childOf(t, h, parent, "Builder", where)
	return parent, child, start
}

func TestChildChangesCountOnlyItsOwnCommits(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	parent, child, _ := stackedChild(t, h, threads.WhereWorktree)
	write(t, child.Worktree, "child.txt", "one\n")
	gitIn(t, child.Worktree, "add", "child.txt")
	gitIn(t, child.Worktree, "commit", "-m", "child")

	if got, want := h.Threads().Changes(child.ID), (threads.Changes{Base: parent.Branch, Added: 1}); got != want {
		t.Errorf("child changes = %+v, want %+v", got, want)
	}
	if got := h.Threads().Changes(parent.ID).Added; got != 3 {
		t.Errorf("parent added = %d, want 3", got)
	}
}

func TestChildChangesCountFromMainOnceRebasedOffItsStart(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	_, child, start := stackedChild(t, h, threads.WhereWorktree)
	write(t, child.Worktree, "child.txt", "one\n")
	gitIn(t, child.Worktree, "add", "child.txt")
	gitIn(t, child.Worktree, "commit", "-m", "child")
	gitIn(t, child.Worktree, "rebase", "--onto", "origin/main", start)

	if got, want := h.Threads().Changes(child.ID), (threads.Changes{Base: "origin/main", Added: 1}); got != want {
		t.Errorf("child changes = %+v, want %+v", got, want)
	}
}

func TestChildChangesLeaveOutWhatLandedOnMainItRebasedOnto(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	parent := issueThread(h, t, 7)
	child := childOf(t, h, parent, "Builder", threads.WhereWorktree)
	write(t, h.Dir, "theirs.txt", "1\n2\n3\n4\n")
	gitIn(t, h.Dir, "add", "theirs.txt")
	gitIn(t, h.Dir, "commit", "-m", "theirs")
	gitIn(t, h.Dir, "push", "origin", "main")
	write(t, child.Worktree, "child.txt", "one\n")
	gitIn(t, child.Worktree, "add", "child.txt")
	gitIn(t, child.Worktree, "commit", "-m", "child")
	gitIn(t, child.Worktree, "rebase", "origin/main")

	if got, want := h.Threads().Changes(child.ID), (threads.Changes{Base: "origin/main", Added: 1}); got != want {
		t.Errorf("child changes = %+v, want %+v", got, want)
	}
}

func TestChildChangesLeaveOutTheParentsCommitsItRebasedOnto(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	parent, child, _ := stackedChild(t, h, threads.WhereWorktree)
	write(t, parent.Worktree, "later.txt", "1\n2\n")
	gitIn(t, parent.Worktree, "add", "later.txt")
	gitIn(t, parent.Worktree, "commit", "-m", "later")
	write(t, child.Worktree, "child.txt", "one\n")
	gitIn(t, child.Worktree, "add", "child.txt")
	gitIn(t, child.Worktree, "commit", "-m", "child")
	gitIn(t, child.Worktree, "rebase", parent.Branch)

	if got, want := h.Threads().Changes(child.ID), (threads.Changes{Base: parent.Branch, Added: 1}); got != want {
		t.Errorf("child changes = %+v, want %+v", got, want)
	}
}

func TestChildInItsParentsFolderCountsAsToday(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	parent, child, _ := stackedChild(t, h, threads.WhereFolder)

	got, want := h.Threads().Changes(child.ID), h.Threads().Changes(parent.ID)
	if got != want || got.Added != 3 {
		t.Errorf("child changes = %+v, parent's = %+v, want the same with 3 added", got, want)
	}
}

func TestChildOnAnIssueCountsFromMain(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	parent := issueThread(h, t, 7)
	child, err := h.Threads().CreateChild(context.Background(), threads.ChildOptions{Parent: parent.ID, Task: "keep working", Title: "Issue", Access: parent.Access, Where: threads.WhereIssue, Issue: 8})
	if err != nil {
		t.Fatal(err)
	}
	write(t, child.Worktree, "child.txt", "one\n")
	gitIn(t, child.Worktree, "add", "child.txt")
	gitIn(t, child.Worktree, "commit", "-m", "child")

	if got, want := h.Threads().Changes(child.ID), (threads.Changes{Base: "origin/main", Added: 1}); got != want {
		t.Errorf("child changes = %+v, want %+v", got, want)
	}
}
