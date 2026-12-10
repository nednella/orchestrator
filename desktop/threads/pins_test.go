package threads_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nednella/orchestrator/desktop/internal/apptest"
	"github.com/nednella/orchestrator/internal/thread"
)

func pinOf(h *apptest.Harness, id string) string {
	got, _ := h.Thread(id)
	return got.Pin
}

func TestPinOutlivesARestart(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s, err := h.Threads().Create(h.Threads().Current(), "work", "", 0, thread.Supervised)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.PinThread(s.ID, "n"); err != nil {
		t.Fatal(err)
	}
	if got := pinOf(h, s.ID); got != "n" {
		t.Fatalf("pin = %q, want n", got)
	}
	h.App.Stop()
	second := h.Restart(t)
	if got := pinOf(second, s.ID); got != "n" {
		t.Fatalf("pin after a restart = %q, want n", got)
	}
	if err := second.UnpinThread(s.ID); err != nil {
		t.Fatal(err)
	}
	if got := pinOf(second, s.ID); got != "" {
		t.Errorf("pin after the unpin = %q", got)
	}
}

func TestPinRefusesAnOrderTheFrontEndDoesNotMake(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s, err := h.Threads().Create(h.Threads().Current(), "work", "", 0, thread.Supervised)
	if err != nil {
		t.Fatal(err)
	}
	for _, order := range []string{"", "A", "na", "n1", "../x"} {
		if err := h.PinThread(s.ID, order); err == nil {
			t.Errorf("pin at %q was taken", order)
		}
	}
	if err := h.PinThread("demo/zzzzzzzz", "n"); err == nil {
		t.Error("a pin of no thread was taken")
	}
	if got := pinOf(h, s.ID); got != "" {
		t.Errorf("pin = %q, want none", got)
	}
}

func TestTheOwnersSleepUnpins(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s, err := h.Threads().Create(h.Threads().Current(), "work", "", 0, thread.Supervised)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.PinThread(s.ID, "n"); err != nil {
		t.Fatal(err)
	}
	if err := h.SettleThread(s.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the thread settled", func() bool { return stateOf(h, s.ID) == "settled" })
	if got := pinOf(h, s.ID); got != "" {
		t.Errorf("pin after the owner's sleep = %q", got)
	}
}

func TestPinWakesASleepingThread(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	before := talkedThenSettled(t, h)
	if err := h.PinThread(before.ID, "n"); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.Thread(before.ID); got.State == "settled" || got.Pin != "n" {
		t.Fatalf("row after the pin = %+v, want it awake and pinned", got)
	}
	eventually(t, "claude resuming the conversation", resumes(t, h, before.ID, "fake-session"))
}

func TestAnAccessChangeKeepsThePin(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s, err := h.Threads().Create(h.Threads().Current(), "work", "", 0, thread.Supervised)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.PinThread(s.ID, "n"); err != nil {
		t.Fatal(err)
	}
	if err := h.SetAccess(s.ID, "full"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the thread running with full access", func() bool {
		got, _ := h.Thread(s.ID)
		return got.Access == thread.Full && got.State != "settled"
	})
	if got := pinOf(h, s.ID); got != "n" {
		t.Errorf("pin after the access change = %q, want n", got)
	}
}

func TestAMergedPRUnpins(t *testing.T) {
	t.Parallel()
	h := apptest.NewWith(t, apptest.Options{ProjectExtra: "    cleanup_mode: {merge: manual}\n"})
	repoFixture(t, h)
	s := issueThread(h, t, 7)
	pushWork(t, s.Worktree)
	if err := h.PinThread(s.ID, "n"); err != nil {
		t.Fatal(err)
	}
	openThenMerge(h)
	if got, _ := h.Thread(s.ID); got.State != "settled" || got.Pin != "" {
		t.Fatalf("after the merge = %+v, want it asleep and unpinned", got)
	}
}

func TestDeleteUnpins(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s, err := h.Threads().Create(h.Threads().Current(), "work", "", 0, thread.Supervised)
	if err != nil {
		t.Fatal(err)
	}
	other, err := h.Threads().Create(h.Threads().Current(), "other", "", 0, thread.Supervised)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{s.ID, other.ID} {
		if err := h.PinThread(id, "n"); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.DeleteThread(s.ID, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(h.State, "data", "main", "pins.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), s.ID) || !strings.Contains(string(data), other.ID) {
		t.Errorf("pins.json after the delete = %s, want only the other thread", data)
	}
}
