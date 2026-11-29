package threads_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Not parallel: it puts a fake tmux on the process PATH.
func TestDeleteReturnsBeforeTheThreadIsStopped(t *testing.T) {
	h := newHarness(t)
	s, err := h.StartThread("work", "")
	if err != nil {
		t.Fatal(err)
	}
	chatLog, _ := hostFiles(h, s.ID)
	newFakeTmux(t).slowKill(t, "2")

	began := time.Now()
	if err := h.DeleteThreadAsApp(s.ID, false); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(began); took > 800*time.Millisecond {
		t.Errorf("the call took %v, which the slow stop of the thread holds up", took)
	}
	if _, listed := h.Thread(s.ID); listed {
		t.Error("the row is still on the list when the call returns")
	}
	for _, row := range h.Rec.LastThreads() {
		if row.ID == s.ID {
			t.Errorf("the threads event still lists the thread: %+v", row)
		}
	}
	if !tmuxHas(h, s.ID) {
		t.Error("the thread was stopped before the call returned; the test cannot tell")
	}
	eventually(t, "the thread to be gone", func() bool { return !tmuxHas(h, s.ID) && !hasState(t, h, s.ID) && !exists(chatLog) })
	eventually(t, "the delete to be told as done", func() bool { return h.Rec.Count("delete:done") == 1 })
	if got := h.Rec.LastPayload("delete:done"); got == nil || got.(map[string]string)["id"] != s.ID || got.(map[string]string)["project"] != "main" {
		t.Errorf("delete:done = %v, want the thread and its project", got)
	}
	if err := h.DeleteThreadAsApp(s.ID, false); err == nil {
		t.Error("a second delete of the gone thread was taken")
	}
}

func TestRefusedDeleteBringsTheRowBack(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	pushWork(t, s.Worktree)
	if err := os.WriteFile(filepath.Join(s.Worktree, "notes.txt"), []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := h.DeleteThreadAsApp(s.ID, true); err != nil {
		t.Fatalf("the call = %v, want it to return and the refusal to come after", err)
	}
	eventually(t, "the refusal to be told", func() bool { return h.Rec.Count("delete:refused") == 1 })
	if got, _ := h.Rec.LastPayload("delete:refused").(map[string]string); got["id"] != s.ID || got["project"] != "main" || got["error"] == "" {
		t.Errorf("delete:refused = %v, want the thread, its project and why", got)
	}
	if h.Rec.Count("delete:done") != 0 {
		t.Error("a refused delete was told as done")
	}
	eventually(t, "the row to come back", func() bool {
		row, listed := h.Thread(s.ID)
		return listed && row.Cleanup == "blocked"
	})
	if !tmuxHas(h, s.ID) || !hasState(t, h, s.ID) || !exists(s.Worktree) {
		t.Errorf("the thread: running %v, state file %v, worktree %v; want it all as it was", tmuxHas(h, s.ID), hasState(t, h, s.ID), exists(s.Worktree))
	}
	// The thread can be deleted again once the work is gone from the worktree.
	if err := h.DeleteThread(s.ID, false); err != nil {
		t.Errorf("a delete without the worktree = %v", err)
	}
}

// Not parallel: it puts a fake tmux on the process PATH.
func TestQuitLetsTheDeleteThatRunsEnd(t *testing.T) {
	h := newHarness(t)
	s, err := h.StartThread("work", "")
	if err != nil {
		t.Fatal(err)
	}
	newFakeTmux(t).slowKill(t, "1")
	if err := h.DeleteThreadAsApp(s.ID, false); err != nil {
		t.Fatal(err)
	}
	h.App.Stop()
	if tmuxHas(h, s.ID) || hasState(t, h, s.ID) {
		t.Errorf("the quit did not wait for the delete: the thread runs %v, its state file is there %v", tmuxHas(h, s.ID), hasState(t, h, s.ID))
	}
}

// Not parallel: it puts a fake tmux on the process PATH.
func TestQuitDoesNotWaitLongerThanItsBoundForADelete(t *testing.T) {
	h := newHarness(t)
	s, err := h.StartThread("work", "")
	if err != nil {
		t.Fatal(err)
	}
	h.Threads().SetDeleteQuitWait(300 * time.Millisecond)
	tmux := newFakeTmux(t)
	tmux.slowKill(t, "20")
	defer tmux.releaseKill(t)
	if err := h.DeleteThreadAsApp(s.ID, false); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	h.App.Stop()
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("the quit took %v, over its bound for a delete", took)
	}
}

// Not parallel: it puts a fake tmux on the process PATH.
func TestDeleteTheAppDidNotFinishLeavesTheThreadAsItWas(t *testing.T) {
	h := newHarness(t)
	s, err := h.StartThread("work", "")
	if err != nil {
		t.Fatal(err)
	}
	h.Threads().SetDeleteQuitWait(200 * time.Millisecond)
	tmux := newFakeTmux(t)
	tmux.slowKill(t, "20")
	if err := h.DeleteThreadAsApp(s.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, listed := h.Thread(s.ID); listed {
		t.Fatal("the row is still listed while the delete runs")
	}
	// The app quits while the stop is still on its way, which the quit does not wait for past its bound.
	h.App.Stop()
	// The stop of the thread, which the quit did not wait for, fails; the delete then ends and leaves nothing running.
	tmux.releaseKill(t)
	h.Threads().FinishDeletes(10 * time.Second)
	if !tmuxHas(h, s.ID) || !hasState(t, h, s.ID) {
		t.Fatalf("after the quit the thread runs %v, its state file is there %v: want it as it was", tmuxHas(h, s.ID), hasState(t, h, s.ID))
	}
	second := h.Restart(t)
	row, listed := second.Thread(s.ID)
	if !listed || row.State == "settled" {
		t.Errorf("after the restart the thread is %+v, listed %v: want it as it was, running", row, listed)
	}
}

func TestDeleteWithTheWorktreeIsNotRefusedForTheThreadsOwnTurn(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, message, state string }{
		{"a reply that ends in a question", "question", "waiting"},
		{"a turn that runs", "tool wait", "working"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			repoFixture(t, h)
			s := issueThread(h, t, 7)
			if _, err := h.ChatSend(s.ID, tt.message); err != nil {
				t.Fatal(err)
			}
			eventually(t, "the thread to be "+tt.state, func() bool { return stateOf(h, s.ID) == tt.state })

			if err := h.DeleteThread(s.ID, true); err != nil {
				t.Fatalf("Delete = %v, want the thread's own turn not to keep its worktree", err)
			}
			if _, listed := h.Thread(s.ID); listed || exists(s.Worktree) {
				t.Errorf("the thread is listed: %v, its worktree is there: %v", listed, exists(s.Worktree))
			}
		})
	}
}

// Not parallel: it puts a fake tmux on the process PATH.
func TestStartOfTheIssueWaitsForTheDeleteOfItsThread(t *testing.T) {
	h := newHarness(t)
	repoFixture(t, h)
	old := issueThread(h, t, 7)
	newFakeTmux(t).slowKill(t, "2")

	if err := h.DeleteThreadAsApp(old.ID, true); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	got, err := h.StartIssue(7)
	if err != nil {
		t.Fatalf("the start of the issue = %v, want it to wait for the delete and start a new thread", err)
	}
	if got.ID == old.ID || got.Issue != 7 || got.State == "settled" {
		t.Errorf("the start gave %+v, want a new thread of issue 7, not %s", got, old.ID)
	}
	if time.Since(began) < time.Second {
		t.Errorf("the start came after %v, before the delete could have ended", time.Since(began))
	}
	if rows := h.Threads().List(); len(rows) != 1 || rows[0].ID != got.ID {
		t.Errorf("rows = %+v, want only the new thread", rows)
	}
}

// Not parallel: it puts a fake tmux on the process PATH.
func TestDeleteOfAStartWithoutTheBoxLeavesItsWorktree(t *testing.T) {
	h := newHarness(t)
	repoFixture(t, h)
	newFakeTmux(t).fail(t, "slow-new", true)
	s, err := h.NewThreadLater("Changed my mind", "oops")
	if err != nil {
		t.Fatal(err)
	}
	// The worktree is made and the agent is on its way.
	eventually(t, "the agent to be starting", func() bool {
		row, _ := h.Thread(s.ID)
		return row.Detail == "Starting Claude" && exists(filepath.Join(h.Dir, "trees", tempBranchOf(s.ID)))
	})
	if err := h.DeleteThread(s.ID, false); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(h.Dir, "trees", tempBranchOf(s.ID))) {
		t.Errorf("the worktree is gone, though the box was not ticked; trees: %v", worktreesOf(t, h.Dir))
	}
	if rows := h.Threads().List(); len(rows) != 0 || hasState(t, h, s.ID) {
		t.Errorf("rows = %+v, state file there %v", rows, hasState(t, h, s.ID))
	}
	if records := madeRecords(t, h); len(records) != 0 {
		t.Errorf("records = %+v, want the worktree no longer the thread's", records)
	}
}
