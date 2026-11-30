package threads_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nednella/orchestrator/desktop/evidence"
	"github.com/nednella/orchestrator/desktop/internal/apptest"
	"github.com/nednella/orchestrator/desktop/stats"
	"github.com/nednella/orchestrator/desktop/threads"
	"github.com/nednella/orchestrator/internal/activity"
	"github.com/nednella/orchestrator/internal/bus"
	"github.com/nednella/orchestrator/internal/project"
	"github.com/nednella/orchestrator/internal/thread"
)

// tmpOf is the thread's own temp folder.
func tmpOf(h *apptest.Harness, id string) string {
	name, _ := thread.ParseName(id)
	return filepath.Join(h.State, "data", name.Project, "tmp", name.Token)
}

// handoverOf is where the thread's handover is kept.
func handoverOf(h *apptest.Harness, id string) string {
	name, _ := thread.ParseName(id)
	return filepath.Join(h.State, "data", name.Project, "handovers", name.Token+".md")
}

// hasState says whether the thread has a state file.
func hasState(t *testing.T, h *apptest.Harness, id string) bool {
	t.Helper()
	rec, err := bus.ReadState(h.State, id)
	if err != nil {
		t.Fatal(err)
	}
	return rec.Thread != ""
}

// talked is a thread whose chat log has the message hello.
func talked(t *testing.T, h *apptest.Harness) threads.Thread {
	t.Helper()
	s, err := h.Threads().Create(h.Threads().Current(), "work", "hello", 0, thread.Supervised)
	if err != nil {
		t.Fatal(err)
	}
	chatLog, _ := hostFiles(h, s.ID)
	eventually(t, "the chat log", func() bool {
		data, _ := os.ReadFile(chatLog)
		return strings.Contains(string(data), `"kind":"user"`)
	})
	return s
}

func inList(list []threads.Thread, id string) bool {
	return slices.ContainsFunc(list, func(s threads.Thread) bool { return s.ID == id })
}

func TestDeleteRemovesTheThreadAndItsChat(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s, _, err := h.Threads().CreateIssue(h.Threads().Current(), "#12 work", "hello", 12, project.Action{Name: "Work"}, nil, "what came before", threads.StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	chatLog, socket := hostFiles(h, s.ID)
	eventually(t, "the chat log", func() bool { data, _ := os.ReadFile(chatLog); return strings.Contains(string(data), `"kind":"user"`) })
	other, err := h.StartThread("other", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := evidence.New(filepath.Join(h.State, "data"), stats.NewLog(filepath.Join(h.State, "data"), "testtest")).AddText(s.ID, "proof", "", "agent"); err != nil {
		t.Fatal(err)
	}
	if err := h.SettleThread(s.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the thread settled", func() bool { got, _ := h.Thread(s.ID); return got.State == "settled" })
	// A host that dies without its shutdown leaves its socket behind.
	if err := os.WriteFile(socket, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{tmpOf(h, s.ID), handoverOf(h, s.ID), evidenceDir(h, s.ID)} {
		if !exists(path) {
			t.Fatalf("%s is not there before the delete", path)
		}
	}
	started := len(h.Events(t, activity.ThreadStart))

	if err := h.DeleteThread(s.ID, false); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the row gone from the threads event", func() bool {
		list := h.Rec.LastThreads()
		return !inList(list, s.ID) && inList(list, other.ID)
	})
	if hasState(t, h, s.ID) {
		t.Error("the state file is still there")
	}
	for _, path := range []string{chatLog, evidenceDir(h, s.ID), handoverOf(h, s.ID), tmpOf(h, s.ID), socket} {
		if exists(path) {
			t.Errorf("%s is still there", path)
		}
	}
	if got := len(h.Events(t, activity.ThreadStart)); got != started {
		t.Errorf("start events = %d, want the %d from before the delete kept", got, started)
	}
	time.Sleep(2500 * time.Millisecond) // a poll must not bring it back
	if _, ok := h.Thread(s.ID); ok {
		t.Error("a poll brought the deleted thread back")
	}
	if err, want := h.DeleteThread(s.ID, false), "Thread "+s.ID+" was deleted"; err == nil || err.Error() != want {
		t.Errorf("a second Delete = %v, want %q", err, want)
	}
}

func TestDeleteIsHeard(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		child bool // the thread has a running child, which refuses its delete
		want  int
	}{
		{"a delete", false, 1},
		{"a refused delete", true, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := apptest.New(t)
			s, err := h.NewThread("ask", "", "", "", "read")
			if err != nil {
				t.Fatal(err)
			}
			if tt.child {
				if _, err := h.Threads().CreateChild(context.Background(), threads.ChildOptions{Parent: s.ID, Task: "keep working", Title: "Helper", Access: s.Access, Where: threads.WhereFolder}); err != nil {
					t.Fatal(err)
				}
			}
			var heard []string
			h.Threads().OnDelete(func(id string) { heard = append(heard, id) })
			if err := h.DeleteThread(s.ID, false); (err != nil) != tt.child {
				t.Fatalf("DeleteThread = %v, want refused %v", err, tt.child)
			}
			if len(heard) != tt.want || tt.want > 0 && heard[0] != s.ID {
				t.Errorf("heard %q, want %d deletes of %s", heard, tt.want, s.ID)
			}
		})
	}
}

func TestDeleteSurvivesARestart(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := talked(t, h)
	if err := h.SettleThread(s.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the thread settled", func() bool { got, _ := h.Thread(s.ID); return got.State == "settled" })
	if err := h.DeleteThread(s.ID, false); err != nil {
		t.Fatal(err)
	}

	fresh := h.Restart(t)
	fresh.Threads().Refresh()
	fresh.Threads().Refresh()
	if _, ok := fresh.Thread(s.ID); ok {
		t.Error("the deleted thread came back after a restart")
	}
	if hasState(t, fresh, s.ID) {
		t.Error("the restart wrote a state file for the deleted thread")
	}
	if _, err := fresh.WakeThread(s.ID); err == nil {
		t.Error("WakeThread after a restart woke the deleted thread")
	}
}

func TestDeletedThreadRefusesMessages(t *testing.T) {
	t.Parallel()
	t.Run("the chat and a wake", func(t *testing.T) {
		h := apptest.New(t)
		s := talked(t, h)
		if err := h.SettleThread(s.ID); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the thread settled", func() bool { got, _ := h.Thread(s.ID); return got.State == "settled" })
		if err := h.DeleteThread(s.ID, false); err != nil {
			t.Fatal(err)
		}
		want := "Thread " + s.ID + " was deleted"
		if _, err := h.ChatSend(s.ID, "again"); err == nil || err.Error() != want {
			t.Errorf("ChatSend = %v, want %q", err, want)
		}
		if _, err := h.WakeThread(s.ID); err == nil || err.Error() != want {
			t.Errorf("WakeThread = %v, want %q", err, want)
		}
		if err := h.TypeInto(s.ID, "again"); err == nil || err.Error() != want {
			t.Errorf("TypeInto = %v, want %q", err, want)
		}
		if tmuxHas(h, s.ID) {
			t.Error("the deleted thread runs again")
		}
		chatLog, _ := hostFiles(h, s.ID)
		if exists(chatLog) {
			t.Error("a refused message made the chat log again")
		}
	})

	t.Run("a PR review wakes nothing", func(t *testing.T) {
		h := apptest.New(t)
		s := startIssueThread(h, t, 12)
		h.GH.SetPR(prJSON("OPEN", false, "[]", 0, 0))
		h.RefreshPRs()
		if err := h.SettleThread(s.ID); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the thread settled", func() bool { got, _ := h.Thread(s.ID); return got.State == "settled" })
		if err := h.DeleteThread(s.ID, false); err != nil {
			t.Fatal(err)
		}
		h.GH.SetPR(prJSON("OPEN", false, "[]", 0, 1))
		h.RefreshPRs()
		time.Sleep(500 * time.Millisecond)
		if tmuxHas(h, s.ID) || len(h.Threads().List()) != 0 {
			t.Errorf("a PR review woke the deleted thread: running %v, rows %+v", tmuxHas(h, s.ID), h.Threads().List())
		}
		if hasState(t, h, s.ID) {
			t.Error("the PR review wrote a state file for the deleted thread")
		}
	})

	t.Run("a start of its issue makes a new thread", func(t *testing.T) {
		h := apptest.New(t)
		s, err := h.StartIssue(7)
		if err != nil {
			t.Fatal(err)
		}
		ended(t, h, s)
		if err := h.DeleteThread(s.ID, false); err != nil {
			t.Fatal(err)
		}
		got, err := h.StartIssue(7)
		if err != nil {
			t.Fatal(err)
		}
		if got.ID == s.ID || got.State == "settled" || got.Issue != 7 {
			t.Errorf("start of a deleted thread's issue = %+v, want a new thread", got)
		}
		if tmuxHas(h, s.ID) || hasState(t, h, s.ID) {
			t.Error("the start of its issue took the deleted thread back")
		}
	})
}

func TestDeleteOfALiveThreadStopsIt(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := talked(t, h)
	transcript := filepath.Join(t.TempDir(), "conv.jsonl")
	appendLines(t, transcript, assistantLine("msg_1", time.Now().Add(100*time.Millisecond), 1000, 100))
	h.Observe(t, s.ID, "UserPromptSubmit", fmt.Sprintf(`{"prompt":"go","transcript_path":%q}`, transcript))
	eventually(t, "the turn's tokens on the row", func() bool { row, _ := h.Thread(s.ID); return row.Tokens == 1100 })
	chatLog, socket := hostFiles(h, s.ID)

	if err := h.DeleteThread(s.ID, false); err != nil {
		t.Fatal(err)
	}
	if tmuxHas(h, s.ID) {
		t.Error("the thread still runs after the delete")
	}
	if _, ok := h.Thread(s.ID); ok {
		t.Error("the deleted thread still has a row")
	}
	time.Sleep(300 * time.Millisecond) // the host's exit and a late usage count come after the stop
	if hasState(t, h, s.ID) || exists(chatLog) || exists(tmpOf(h, s.ID)) || exists(socket) {
		t.Errorf("state file there: %v, chat log there: %v, temp folder there: %v, socket there: %v", hasState(t, h, s.ID), exists(chatLog), exists(tmpOf(h, s.ID)), exists(socket))
	}
	if used := h.Events(t, activity.Usage); len(used) != 1 || used[0].Tokens.Total() != 1100 {
		t.Errorf("usage events = %+v, want the turn's usage recorded once", used)
	}
}

func TestDeleteWithTheWorktreeRemovesItAndKeepsTheBranch(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	wt := s.Worktree
	pushWork(t, wt)
	head := gitIn(t, wt, "rev-parse", "HEAD")
	chatLog, _ := hostFiles(h, s.ID)
	if got := h.OwnWorktree(s.ID); got != wt {
		t.Fatalf("OwnWorktree = %q, want %s", got, wt)
	}

	if err := h.DeleteThread(s.ID, true); err != nil {
		t.Fatal(err)
	}
	if exists(wt) || strings.Contains(gitIn(t, h.Dir, "worktree", "list", "--porcelain"), wt) {
		t.Errorf("the worktree is still there: on disk %v, git lists %s", exists(wt), gitIn(t, h.Dir, "worktree", "list", "--porcelain"))
	}
	if got := gitIn(t, h.Dir, "rev-parse", "refs/heads/issue-7"); got != head {
		t.Errorf("issue-7 is at %q, want %s", got, head)
	}
	if _, ok := h.Thread(s.ID); ok || tmuxHas(h, s.ID) || hasState(t, h, s.ID) || exists(chatLog) {
		t.Errorf("the thread: row there %v, running %v, state file there %v, chat log there %v", ok, tmuxHas(h, s.ID), hasState(t, h, s.ID), exists(chatLog))
	}
	if records := madeRecords(t, h); len(records) != 0 {
		t.Errorf("records = %+v, want the thread's gone with it", records)
	}
	log := h.Cleanups()
	if len(log) != 1 || log[0].Status != "done" || log[0].ThreadTitle != "#7 work" {
		t.Fatalf("log = %+v", log)
	}
	if want := []string{"worktree " + wt, "thread put to sleep", "temp folder"}; !slices.Equal(log[0].Removed, want) {
		t.Errorf("removed = %q, want %q", log[0].Removed, want)
	}
	if got := h.Events(t, activity.Cleanup); len(got) != 1 || got[0].Label != "done" || got[0].Thread != s.ID {
		t.Errorf("cleanup events = %+v", got)
	}
}

func TestDeleteWithTheWorktreeIsRefusedWhileItHoldsWork(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	wt := s.Worktree
	pushWork(t, wt)
	notes := filepath.Join(wt, "notes.txt")
	if err := os.WriteFile(notes, []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	chatLog, _ := hostFiles(h, s.ID)

	err := h.DeleteThread(s.ID, true)
	if want := fmt.Sprintf("Thread %d keeps its worktree: the worktree of issue-7 has uncommitted changes. Untick the box to keep the worktree, or clean Thread %d up first", s.N, s.N); err == nil || err.Error() != want {
		t.Errorf("Delete = %v, want %q", err, want)
	}
	if got, ok := h.Thread(s.ID); !ok || got.State == "settled" || got.Worktree != wt {
		t.Errorf("the row = %+v, there %v; want it running, with its worktree", got, ok)
	}
	if !tmuxHas(h, s.ID) || !hasState(t, h, s.ID) || !exists(chatLog) {
		t.Errorf("the thread: running %v, state file there %v, chat log there %v", tmuxHas(h, s.ID), hasState(t, h, s.ID), exists(chatLog))
	}
	if !exists(notes) || worktreesOf(t, h.Dir)["issue-7"] != realDir(t, wt) {
		t.Errorf("the worktree: notes there %v, worktrees %v", exists(notes), worktreesOf(t, h.Dir))
	}
	if records := madeRecords(t, h); len(records) != 1 || records[0].Removed != 0 {
		t.Errorf("records = %+v", records)
	}
	if log := h.Cleanups(); len(log) != 1 || log[0].Status != "blocked" || len(log[0].Removed) != 0 {
		t.Errorf("log = %+v", log)
	}
}

func TestDeleteWithoutTheWorktreeLeavesItOnDisk(t *testing.T) {
	t.Parallel()
	ran := filepath.Join(t.TempDir(), "ran")
	h := apptest.NewWith(t, apptest.Options{CleanupCommand: noteCleanups(ran)})
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	wt := s.Worktree
	commitIn(t, wt, "unpushed.txt")
	head := gitIn(t, wt, "rev-parse", "HEAD")
	notes := filepath.Join(wt, "notes.txt")
	if err := os.WriteFile(notes, []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := h.DeleteThread(s.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.Thread(s.ID); ok || tmuxHas(h, s.ID) {
		t.Errorf("the thread: row there %v, running %v", ok, tmuxHas(h, s.ID))
	}
	if !exists(notes) || worktreesOf(t, h.Dir)["issue-7"] != realDir(t, wt) {
		t.Errorf("the worktree: notes there %v, worktrees %v", exists(notes), worktreesOf(t, h.Dir))
	}
	if got := gitIn(t, wt, "rev-parse", "HEAD"); got != head {
		t.Errorf("the worktree is at %s, want %s", got, head)
	}
	if records := madeRecords(t, h); len(records) != 0 {
		t.Errorf("records = %+v, want the thread's gone with it", records)
	}
	if runs, log := cleanupRuns(ran), h.Cleanups(); len(runs) != 0 || len(log) != 0 {
		t.Errorf("clean-up runs %q, log %+v; want none", runs, log)
	}

	// No longer orchestrator's: a new thread of the issue runs in it as in one a human made, and no clean-up removes it.
	again := startIssueThread(h, t, 7)
	if again.Branch != "issue-7" || again.Worktree != "" || realDir(t, panePath(t, h, again.ID)) != realDir(t, wt) {
		t.Errorf("the new thread of #7 = %+v in %s, want it in %s, unrecorded", again, panePath(t, h, again.ID), wt)
	}
	if err := h.Cleanup(again.ID, true); err != nil {
		t.Fatal(err)
	}
	if !exists(notes) || len(cleanupRuns(ran)) != 0 {
		t.Errorf("a forced clean-up of the new thread: notes there %v, runs %q", exists(notes), cleanupRuns(ran))
	}
}

func TestSharedWorktreeIsNotOffered(t *testing.T) {
	t.Parallel()
	t.Run("a fork, running and asleep", func(t *testing.T) {
		h, wt, ran, src, fork := forkHarness(t)
		wantShared := fmt.Sprintf("Thread %d keeps its worktree: Thread #7 work (fork) also works in this worktree. Delete it without the worktree", src.N)
		for _, state := range []string{"running", "asleep"} {
			if state == "asleep" {
				if err := h.SettleThread(fork.ID); err != nil {
					t.Fatal(err)
				}
				eventually(t, "the fork settled", func() bool { return stateOf(h, fork.ID) == "settled" })
			}
			if got := h.OwnWorktree(src.ID); got != "" {
				t.Errorf("%s: OwnWorktree = %q, want none", state, got)
			}
			if err := h.DeleteThread(src.ID, true); err == nil || err.Error() != wantShared {
				t.Errorf("%s: Delete = %v, want %q", state, err, wantShared)
			}
			if _, ok := h.Thread(src.ID); !ok || !exists(wt) || len(cleanupRuns(ran)) != 0 {
				t.Errorf("%s: the source's row there %v, worktree there %v, clean-up runs %q", state, ok, exists(wt), cleanupRuns(ran))
			}
		}
		if h.OwnWorktree(fork.ID) != "" {
			t.Error("the fork is offered the source's worktree")
		}

		if err := h.DeleteThread(src.ID, false); err != nil {
			t.Fatal(err)
		}
		if !exists(wt) || len(cleanupRuns(ran)) != 0 {
			t.Errorf("worktree there %v, clean-up runs %q", exists(wt), cleanupRuns(ran))
		}
		if got, ok := h.Thread(fork.ID); !ok || got.ForkOf != src.ID {
			t.Errorf("the fork = %+v, %v", got, ok)
		}
	})

	t.Run("a command in a shell", func(t *testing.T) {
		h := shellHarness(t)
		repoFixture(t, h)
		s := issueThread(h, t, 7)
		wt := s.Worktree
		pushWork(t, wt)
		h.Observe(t, s.ID, "Stop", fmt.Sprintf(`{"cwd":%q}`, wt))
		eventually(t, "idle", func() bool { return stateOf(h, s.ID) == "idle" })
		shell := newShell(t, h, "")
		cdShell(t, h, shell, wt)
		if got := h.OwnWorktree(s.ID); got != wt {
			t.Errorf("OwnWorktree with an idle shell in it = %q, want %s", got, wt)
		}
		typeIn(t, h, shell, "sleep 60")
		eventually(t, "the command in the worktree", func() bool { return h.OwnWorktree(s.ID) == "" })
		if err := h.ShellClose(shell); err != nil {
			t.Fatal(err)
		}
		if got := h.OwnWorktree(s.ID); got != wt {
			t.Errorf("OwnWorktree once the shell closed = %q, want %s", got, wt)
		}
	})
}

func TestDeleteOfAThreadInTheProjectFolderTouchesNoFolder(t *testing.T) {
	t.Parallel()
	h, s, ran := projectFolderThread(t, "")
	if err := os.WriteFile(filepath.Join(h.Dir, "notes.txt"), []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := h.OwnWorktree(s.ID); got != "" {
		t.Errorf("OwnWorktree = %q, want none", got)
	}
	if err := h.DeleteThread(s.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.Thread(s.ID); ok {
		t.Error("the thread still has a row")
	}
	projectFolderIntact(t, h, "notes.txt")
	if runs, log := cleanupRuns(ran), h.Cleanups(); len(runs) != 0 || len(log) != 0 {
		t.Errorf("clean-up runs %q, log %+v; want none", runs, log)
	}
}

func TestDeleteIsRefusedDuringACleanup(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	pushWork(t, s.Worktree)
	release, done := heldCleanup(t, h, s.ID)

	for _, worktree := range []bool{false, true} {
		err := h.DeleteThread(s.ID, worktree)
		if want := fmt.Sprintf("Thread %d is being cleaned up; delete it when that ends", s.N); err == nil || err.Error() != want {
			t.Errorf("Delete with the worktree %v = %v, want %q", worktree, err, want)
		}
	}
	release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !cleanedUp(h, s.ID)() || exists(s.Worktree) || !hasState(t, h, s.ID) {
		t.Errorf("the clean-up did not finish with the thread kept: worktree there %v", exists(s.Worktree))
	}
}

func TestDeleteRefusesAShell(t *testing.T) {
	t.Parallel()
	h := shellHarness(t)
	work, err := h.StartThread("work", "")
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(h.State, "data", "main")
	// The thread's host makes the chats folder as it starts; the shell's delete must find it there to leave it.
	eventually(t, "the thread's chat log", func() bool { return exists(filepath.Join(project, "chats")) })
	image := filepath.Join(project, "chat-media", "k3x9q0ab", "0123456789abcdef.png")
	if err := os.MkdirAll(filepath.Dir(image), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(image, []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	long := time.Now().Add(-8 * 24 * time.Hour)
	// A shell's name has no token: an older build wrote a state file for one.
	rec := thread.Record{Thread: "main/shell", State: thread.Settled, Event: "SessionEnd", At: long, Identity: thread.Identity{Title: "old"}, SettledAt: long.UnixMilli()}
	if err := bus.WriteState(h.State, rec); err != nil {
		t.Fatal(err)
	}
	h.Threads().Refresh()
	if _, ok := h.Thread("main/shell"); ok {
		t.Error("a shell's state file made a row")
	}
	if err, want := h.DeleteThread("main/shell", false), "the shell is not a thread"; err == nil || err.Error() != want {
		t.Errorf("Delete of a shell's row = %v, want %q", err, want)
	}

	shell, err := h.ShellNew("")
	if err != nil {
		t.Fatal(err)
	}
	if err, want := h.DeleteThread(shell.ID, false), "the shell is not a thread"; err == nil || err.Error() != want {
		t.Errorf("Delete of a live shell = %v, want %q", err, want)
	}
	time.Sleep(100 * time.Millisecond)
	if !tmuxHas(h, shell.ID) {
		t.Error("the shell stopped")
	}
	if !exists(filepath.Join(project, "tmp")) || !exists(tmpOf(h, work.ID)) || !exists(image) || !exists(filepath.Join(project, "chats")) {
		t.Error("the project's tmp, a thread's temp folder, the chat images or the chat logs went with a shell's delete")
	}
}

func TestDeleteWaitingOnAHostThatDoesNotStopHoldsUpNoNewThread(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := talked(t, h)
	if err := h.SettleThread(s.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the thread asleep", func() bool { return stateOf(h, s.ID) == "settled" })
	_, socket := hostFiles(h, s.ID)
	if err := os.Remove(socket); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	stuck, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stuck.Close() })
	go func() {
		for {
			conn, err := stuck.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()

	done := make(chan error, 1)
	go func() { done <- h.DeleteThread(s.ID, false) }()
	eventually(t, "the row gone", func() bool { _, ok := h.Thread(s.ID); return !ok })
	if _, err := h.StartThread("other", ""); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		t.Fatalf("the delete ended (%v) before the new thread started, so it did not wait on the host", err)
	default:
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestDeleteIsRefusedWhileAChildRuns(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	parent := talked(t, h)
	// The child works until stopped: one that finishes goes to sleep once its result went.
	child, err := h.Threads().CreateChild(context.Background(), threads.ChildOptions{Parent: parent.ID, Task: "keep working", Title: "Helper", Access: parent.Access, Where: threads.WhereFolder})
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("Thread %d has a running child, Helper; stop it first", parent.N)
	if got := h.DeletePlan(parent.ID).Refused; got != want {
		t.Errorf("DeletePlan's refusal = %q, want %q", got, want)
	}
	for _, worktree := range []bool{false, true} {
		if err := h.DeleteThread(parent.ID, worktree); err == nil || err.Error() != want {
			t.Errorf("Delete with the worktree %v = %v, want %q", worktree, err, want)
		}
	}
	if _, ok := h.Thread(parent.ID); !ok || !tmuxHas(h, parent.ID) || !hasState(t, h, parent.ID) {
		t.Errorf("the parent: row there %v, running %v, state file there %v", ok, tmuxHas(h, parent.ID), hasState(t, h, parent.ID))
	}

	if err := h.SettleThread(child.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the child asleep", func() bool { return stateOf(h, child.ID) == "settled" })
	if got := h.DeletePlan(parent.ID); got.Refused != "" || !slices.Equal(got.Children, []string{"Helper"}) {
		t.Errorf("DeletePlan once the child sleeps = %+v, want no refusal and the child listed", got)
	}
	if err := h.DeleteThread(parent.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.Thread(child.ID); ok || hasState(t, h, child.ID) {
		t.Errorf("the asleep child: row there %v, state file there %v; want it deleted with its parent", ok, hasState(t, h, child.ID))
	}
}

func TestThreadBeingDeletedIsNotWoken(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	pushWork(t, s.Worktree)
	if err := h.SettleThread(s.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the thread asleep", func() bool { return stateOf(h, s.ID) == "settled" })
	hold := t.TempDir()
	reached, released := filepath.Join(hold, "reached"), filepath.Join(hold, "release")
	gitIn(t, h.Dir, "config", "remote.origin.uploadpack", fmt.Sprintf("touch %s; while [ ! -e %s ]; do sleep 0.05; done; git-upload-pack", reached, released))
	done := make(chan error, 1)
	go func() { done <- h.DeleteThread(s.ID, true) }()
	eventually(t, "the delete held in its clean-up", func() bool { return exists(reached) })

	_, err := h.WakeThread(s.ID)
	if want := fmt.Sprintf("Thread %d is being deleted", s.N); err == nil || err.Error() != want {
		t.Errorf("wake = %v, want %q", err, want)
	}
	if err := os.WriteFile(released, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, ok := h.Thread(s.ID); ok || tmuxHas(h, s.ID) || exists(s.Worktree) {
		t.Errorf("after the delete: row there %v, running %v, worktree there %v", ok, tmuxHas(h, s.ID), exists(s.Worktree))
	}
}

func TestDeleteKeptAfterItsSettleSaysTheThreadIsAsleep(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	wt := s.Worktree
	pushWork(t, wt)
	late, fetched := filepath.Join(wt, "late.txt"), filepath.Join(t.TempDir(), "fetched")
	// The second checks fetch origin after the settle, so a file written at that fetch is one the agent wrote as it stopped.
	gitIn(t, h.Dir, "config", "remote.origin.uploadpack", fmt.Sprintf("if [ -e %s ]; then echo late > %s; fi; touch %s; git-upload-pack", fetched, late, fetched))

	err := h.DeleteThread(s.ID, true)
	if want := fmt.Sprintf("Thread %d keeps its worktree: the worktree of issue-7 has uncommitted changes. It is asleep now. Untick the box to keep the worktree, or clean Thread %d up first", s.N, s.N); err == nil || err.Error() != want {
		t.Errorf("Delete = %v, want %q", err, want)
	}
	if got, ok := h.Thread(s.ID); !ok || got.State != "settled" || got.Cleanup != "blocked" {
		t.Errorf("the row = %+v, there %v; want it asleep, its clean-up kept", got, ok)
	}
	if !hasState(t, h, s.ID) || !exists(late) {
		t.Errorf("state file there %v, the late file there %v", hasState(t, h, s.ID), exists(late))
	}
}

func TestCleanedUpThreadIsNotOfferedAWorktree(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	wt := s.Worktree
	pushWork(t, wt)
	if err := h.Cleanup(s.ID, false); err != nil {
		t.Fatal(err)
	}
	if !cleanedUp(h, s.ID)() || exists(wt) {
		t.Fatalf("the clean-up: done %v, worktree there %v", cleanedUp(h, s.ID)(), exists(wt))
	}
	// A record that lost its removal, with a worktree back at its path, as only a hand edit makes.
	gitIn(t, h.Dir, "worktree", "add", wt, "issue-7")
	records := madeRecords(t, h)
	records[0].Removed = 0
	data, err := json.Marshal(records)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.State, "data", "main", "worktrees.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	fresh := h.Restart(t)

	if got := fresh.OwnWorktree(s.ID); got != "" {
		t.Errorf("OwnWorktree = %q, want none", got)
	}
	if err := fresh.DeleteThread(s.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, ok := fresh.Thread(s.ID); ok || !exists(wt) {
		t.Errorf("row there %v, worktree there %v; want the row gone and the worktree left", ok, exists(wt))
	}
}

func TestDeleteKeptForLocalChangesFetchesNothing(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	wt := s.Worktree
	pushWork(t, wt)
	putToSleep(t, h, s.ID)
	if err := os.WriteFile(filepath.Join(wt, "notes.txt"), []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fetched := filepath.Join(t.TempDir(), "fetched")
	gitIn(t, h.Dir, "config", "remote.origin.uploadpack", fmt.Sprintf("touch %s; git-upload-pack", fetched))

	want := fmt.Sprintf("Thread %d keeps its worktree: the worktree of issue-7 has uncommitted changes. Untick the box to keep the worktree, or clean Thread %d up first", s.N, s.N)
	if err := h.DeleteThread(s.ID, true); err == nil || err.Error() != want {
		t.Errorf("Delete = %v, want %q", err, want)
	}
	if exists(fetched) {
		t.Error("origin was fetched before a refusal that needs no network")
	}
}

func TestDeletePlanSaysWhyALocalChangeKeepsTheWorktree(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	wt := s.Worktree
	pushWork(t, wt)
	putToSleep(t, h, s.ID)
	if got := h.DeletePlan(s.ID); got.Worktrees != 1 || got.Kept != "" {
		t.Fatalf("DeletePlan of a clean worktree = %+v, want one worktree and no reason", got)
	}
	if err := os.WriteFile(filepath.Join(wt, "notes.txt"), []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fetched := filepath.Join(t.TempDir(), "fetched")
	gitIn(t, h.Dir, "config", "remote.origin.uploadpack", fmt.Sprintf("touch %s; git-upload-pack", fetched))

	kept := fmt.Sprintf("Thread %d keeps its worktree: the worktree of issue-7 has uncommitted changes", s.N)
	if got := h.DeletePlan(s.ID); got.Worktrees != 1 || got.Kept != kept {
		t.Errorf("DeletePlan = %+v, want one worktree kept with %q", got, kept)
	}
	if exists(fetched) {
		t.Error("DeletePlan fetched origin")
	}
}

// ownerThread starts a thread of the owner's on its temporary branch, in the worktree orchestrator makes for it;
// repoFixture comes first.
func ownerThread(t *testing.T, h *apptest.Harness, title string) threads.Thread {
	t.Helper()
	s, err := h.NewThreadIn(title, "", "supervised", "")
	if err != nil {
		t.Fatal(err)
	}
	if s.Worktree == "" || s.Branch != tempBranchOf(s.ID) {
		t.Fatalf("the thread = %+v, want it in a worktree on %s", s, tempBranchOf(s.ID))
	}
	return s
}

func TestDeleteWithTheWorktreeRemovesAnEmptyBranch(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := ownerThread(t, h, "Tidy up")
	branch := tempBranchOf(s.ID)
	if got := h.DeletePlan(s.ID); got.Worktrees != 1 || got.BranchGoes != threads.BranchGoesWithWorktree {
		t.Errorf("DeletePlan = %+v, want one worktree and the branch going", got)
	}

	if err := h.DeleteThread(s.ID, true); err != nil {
		t.Fatal(err)
	}
	if exists(s.Worktree) || hasBranch(t, h.Dir, branch) {
		t.Errorf("the worktree there %v, %s there %v; want both gone", exists(s.Worktree), branch, hasBranch(t, h.Dir, branch))
	}
	if log := h.Cleanups(); len(log) != 1 || !slices.Contains(log[0].Removed, "branch "+branch) {
		t.Errorf("log = %+v, want the branch removed", log)
	}
}

func TestDeletePlanKeepsQuietOfAnEmptyBranchWhenACheckKeepsTheWorktree(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := ownerThread(t, h, "Tidy up")
	if err := os.WriteFile(filepath.Join(s.Worktree, "notes.txt"), []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := h.DeletePlan(s.ID); got.Worktrees != 1 || got.Kept == "" || got.BranchGoes != "" {
		t.Errorf("DeletePlan = %+v, want the worktree kept and nothing said of the branch", got)
	}
}

func TestDeleteRemovesANewIssueBranchWithNoCommits(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	if got := h.DeletePlan(s.ID); got.BranchGoes != threads.BranchGoesWithWorktree {
		t.Errorf("DeletePlan = %+v, want the branch going", got)
	}

	if err := h.DeleteThread(s.ID, true); err != nil {
		t.Fatal(err)
	}
	if exists(s.Worktree) || hasBranch(t, h.Dir, "issue-7") {
		t.Errorf("the worktree there %v, issue-7 there %v; want both gone", exists(s.Worktree), hasBranch(t, h.Dir, "issue-7"))
	}
}

func TestDeleteKeepsABranchWithACommit(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := ownerThread(t, h, "Tidy up")
	branch := tempBranchOf(s.ID)
	commitIn(t, s.Worktree, "work.txt")
	// Origin holds the commit, so the worktree may go, but it has no copy of the thread's branch.
	gitIn(t, s.Worktree, "push", "origin", "HEAD:refs/heads/elsewhere")
	head := gitIn(t, s.Worktree, "rev-parse", "HEAD")
	if got := h.DeletePlan(s.ID); got.Worktrees != 1 || got.BranchGoes != "" {
		t.Errorf("DeletePlan = %+v, want one worktree and the branch staying", got)
	}

	if err := h.DeleteThread(s.ID, true); err != nil {
		t.Fatal(err)
	}
	if exists(s.Worktree) {
		t.Error("the worktree is still there")
	}
	if got := gitIn(t, h.Dir, "rev-parse", "refs/heads/"+branch); got != head {
		t.Errorf("%s is at %q, want %s", branch, got, head)
	}
}

func TestDeleteKeepsAnEmptyBranchOnOrigin(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := ownerThread(t, h, "Tidy up")
	branch := tempBranchOf(s.ID)
	gitIn(t, h.Dir, "push", "origin", branch)
	if got := h.DeletePlan(s.ID); got.BranchGoes != "" {
		t.Errorf("DeletePlan = %+v, want the branch staying", got)
	}

	if err := h.DeleteThread(s.ID, true); err != nil {
		t.Fatal(err)
	}
	if exists(s.Worktree) || !hasBranch(t, h.Dir, branch) {
		t.Errorf("the worktree there %v, %s there %v; want only the branch", exists(s.Worktree), branch, hasBranch(t, h.Dir, branch))
	}
}

func TestDeleteWithoutTheWorktreeKeepsTheEmptyBranch(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := ownerThread(t, h, "Tidy up")
	branch := tempBranchOf(s.ID)

	if err := h.DeleteThread(s.ID, false); err != nil {
		t.Fatal(err)
	}
	if !exists(s.Worktree) || !hasBranch(t, h.Dir, branch) {
		t.Errorf("the worktree there %v, %s there %v; want both", exists(s.Worktree), branch, hasBranch(t, h.Dir, branch))
	}
}

// emptyNewBranch checks that orchestrator cut the branch of the thread id's worktree itself and that it holds no commit
// since, so only the kind of clean-up decides whether it goes, and returns the commit it is at.
func emptyNewBranch(t *testing.T, h *apptest.Harness, id, branch string) string {
	t.Helper()
	i := slices.IndexFunc(madeRecords(t, h), func(w threads.Made) bool { return w.Thread == id })
	if i < 0 {
		t.Fatalf("no record of the worktree of %s", id)
	}
	w := madeRecords(t, h)[i]
	if !w.NewBranch || w.BaseOid == "" || gitIn(t, h.Dir, "rev-parse", "refs/heads/"+branch) != w.BaseOid {
		t.Fatalf("the record = %+v, %s at %s; want a new branch at its base", w, branch, gitIn(t, h.Dir, "rev-parse", "refs/heads/"+branch))
	}
	return w.BaseOid
}

func TestPRCleanupNeverDeletesABranch(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	base := emptyNewBranch(t, h, s.ID, "issue-7")

	openThenMerge(h)
	eventually(t, "the thread to be cleaned up", cleanedUp(h, s.ID))
	if exists(s.Worktree) {
		t.Error("the worktree is still there")
	}
	if got := gitIn(t, h.Dir, "rev-parse", "refs/heads/issue-7"); got != base {
		t.Errorf("issue-7 is at %q, want %s", got, base)
	}
}

func TestChildSleepCleanupKeepsItsEmptyBranch(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	parent := issueThread(h, t, 7)
	child := childOf(t, h, parent, "Builder", threads.WhereWorktree)
	base := emptyNewBranch(t, h, child.ID, child.Branch)

	putToSleep(t, h, child.ID)
	if entry := cleanupOf(t, h, child); entry.Status != "done" || exists(child.Worktree) {
		t.Errorf("the clean-up = %+v, worktree there %v; want it removed", entry, exists(child.Worktree))
	}
	if got := gitIn(t, h.Dir, "rev-parse", "refs/heads/"+child.Branch); got != base {
		t.Errorf("%s is at %q, want %s", child.Branch, got, base)
	}
}

func TestDeleteRemovesAnAsleepChildsEmptyBranch(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	parent := ownerThread(t, h, "Lead")
	child := childOf(t, h, parent, "Builder", threads.WhereWorktree)
	emptyNewBranch(t, h, child.ID, child.Branch)
	// A grandchild asleep in the child's worktree keeps it at the child's sleep.
	checker := childOf(t, h, child, "Checker", threads.WhereFolder)
	putToSleep(t, h, checker.ID)
	putToSleep(t, h, child.ID)
	if got := cleanupOf(t, h, child); got.Status != "blocked" || !exists(child.Worktree) {
		t.Fatalf("the child's clean-up at its sleep = %+v, worktree there %v; want it kept", got, exists(child.Worktree))
	}

	if err := h.DeleteThread(parent.ID, true); err != nil {
		t.Fatal(err)
	}
	if exists(child.Worktree) || exists(parent.Worktree) {
		t.Errorf("worktrees there: the child's %v, the parent's %v", exists(child.Worktree), exists(parent.Worktree))
	}
	if hasBranch(t, h.Dir, child.Branch) || hasBranch(t, h.Dir, parent.Branch) {
		t.Errorf("branches: %s", gitIn(t, h.Dir, "branch", "--list"))
	}
}

func TestDeleteWithoutTheWorktreeRemovesASleptChildsEmptyBranch(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	parent := ownerThread(t, h, "Lead")
	child := childOf(t, h, parent, "Builder", threads.WhereWorktree)
	emptyNewBranch(t, h, child.ID, child.Branch)
	putToSleep(t, h, child.ID)
	if got := cleanupOf(t, h, child); got.Status != "done" || exists(child.Worktree) {
		t.Fatalf("the child's clean-up at its sleep = %+v, worktree there %v; want it removed", got, exists(child.Worktree))
	}

	if err := h.DeleteThread(parent.ID, false); err != nil {
		t.Fatal(err)
	}
	if hasBranch(t, h.Dir, child.Branch) || !hasBranch(t, h.Dir, parent.Branch) || !exists(parent.Worktree) {
		t.Errorf("the parent's worktree there %v; branches: %s; want only the child's branch gone", exists(parent.Worktree), gitIn(t, h.Dir, "branch", "--list"))
	}
}

func TestDeleteOfAThreadWhoseWorktreeWentTakesItsEmptyBranch(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	repoFixture(t, h)
	parent := ownerThread(t, h, "Lead")
	child := childOf(t, h, parent, "Builder", threads.WhereWorktree)
	putToSleep(t, h, child.ID)
	if got := cleanupOf(t, h, child); got.Status != "done" {
		t.Fatalf("the child's clean-up at its sleep = %+v, want it done", got)
	}
	if got := h.DeletePlan(child.ID); got.Worktrees != 0 || got.BranchGoes != threads.BranchGoesWithThread {
		t.Errorf("DeletePlan = %+v, want no worktree and the branch going with the thread", got)
	}

	if err := h.DeleteThread(child.ID, false); err != nil {
		t.Fatal(err)
	}
	if hasBranch(t, h.Dir, child.Branch) {
		t.Errorf("%s is still there", child.Branch)
	}
}
