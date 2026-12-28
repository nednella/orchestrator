package threads_test

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/nednella/orchestrator/desktop/internal/apptest"
	"github.com/nednella/orchestrator/desktop/threads"
	"github.com/nednella/orchestrator/internal/bus"
	"github.com/nednella/orchestrator/internal/prompts"
	"github.com/nednella/orchestrator/internal/thread"
)

// orchestrator starts an orchestrator whose children get up to Supervised access, pinned at "n".
func orchestrator(t *testing.T, h *apptest.Harness) threads.Thread {
	t.Helper()
	o, err := h.NewOrchestrator("Ship the importer", "supervised", "n")
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// runsPlanOnly says whether the thread's host was started to keep Claude in plan mode.
func runsPlanOnly(t *testing.T, h *apptest.Harness, id string) bool {
	t.Helper()
	out, err := exec.Command("tmux", "-L", h.Socket, "display-message", "-p", "-t", "="+id+":", "#{pane_start_command}").Output()
	if err != nil {
		t.Fatal(err)
	}
	host, _, _ := strings.Cut(string(out), " -- ")
	return strings.HasSuffix(host, " --plan-only")
}

// isOrchestrator says whether the thread runs as an orchestrator: Read, kept in plan mode, briefed as one and with no
// Read brief.
func isOrchestrator(t *testing.T, h *apptest.Harness, id string) {
	t.Helper()
	args := strings.Join(claudeArgs(t, h, id), " ")
	if !strings.Contains(args, "--permission-mode plan") {
		t.Errorf("args = %s", args)
	}
	prompt := systemPrompt(t, h, id)
	if !strings.Contains(prompt, prompts.Orchestrator("supervised", "AskUserQuestion")) || strings.Contains(prompt, prompts.Read()) {
		t.Errorf("system prompt = %s", prompt)
	}
	if !runsPlanOnly(t, h, id) {
		t.Error("the host does not keep Claude in plan mode")
	}
}

func TestOrchestratorStartsReadAndPinned(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	o := orchestrator(t, h)
	if o.Access != thread.Read || o.Grant != thread.Supervised || o.Pin != "n" || o.Title != "Ship the importer" || o.Parent != "" {
		t.Errorf("orchestrator = %+v", o)
	}
	isOrchestrator(t, h, o.ID)
	if rec, err := bus.ReadState(h.State, o.ID); err != nil || rec.Grant != thread.Supervised {
		t.Errorf("state file = %+v, %v", rec, err)
	}

	plain, err := h.StartThread("plain", "")
	if err != nil {
		t.Fatal(err)
	}
	if plain.Grant != "" || plain.Pin != "" || runsPlanOnly(t, h, plain.ID) {
		t.Errorf("a plain thread = %+v", plain)
	}
}

func TestOrchestratorIsRefused(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	for _, grant := range []string{"read", "", "admin"} {
		if _, err := h.NewOrchestrator("work", grant, "n"); err == nil || err.Error() != "An orchestrator's children get Supervised or Full access" {
			t.Errorf("grant %q: %v", grant, err)
		}
	}
	if _, err := h.NewOrchestrator("work", "supervised", "na"); err == nil {
		t.Error("a pin order that ends in a was taken")
	}
	if list := h.Threads().List(); len(list) != 0 {
		t.Errorf("rows = %+v", list)
	}
}

func TestOrchestratorKeepsItsRoleAtAWakeAndARestart(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	o := orchestrator(t, h)
	// The stand-in names a conversation of its own once it takes the first message, and would replace the one below.
	eventually(t, "the stand-in's own conversation", func() bool {
		rec, _ := bus.ReadState(h.State, o.ID)
		return rec.Conversation == "fake-session"
	})
	withConversation(t, h, o.ID)

	fresh := h.Restart(t)
	eventually(t, "the orchestrator after a restart", func() bool { got, ok := fresh.Thread(o.ID); return ok && got.Grant == thread.Supervised })
	if err := fresh.SettleThread(o.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the orchestrator asleep", func() bool { got, _ := fresh.Thread(o.ID); return got.State == "settled" && got.Grant == thread.Supervised })
	if _, err := fresh.WakeThread(o.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the orchestrator resuming", resumes(t, fresh, o.ID, "abc"))
	got, _ := fresh.Thread(o.ID)
	if got.Access != thread.Read || got.Grant != thread.Supervised {
		t.Errorf("woken orchestrator = %+v", got)
	}
	isOrchestrator(t, fresh, o.ID)
}

func TestOrchestratorGivesItsChildrenUpToItsGrant(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	o := orchestrator(t, h)

	child, err := h.Threads().CreateChild(context.Background(), threads.ChildOptions{Parent: o.ID, Task: "keep working", Title: "Importer", Access: thread.Supervised, Where: threads.WhereFolder})
	if err != nil {
		t.Fatal(err)
	}
	if child.Access != thread.Supervised || child.Grant != "" || runsPlanOnly(t, h, child.ID) {
		t.Errorf("child = %+v", child)
	}
	if _, err := h.Threads().Tell(child.ID, threads.Told{From: o.ID, Text: "also the tests", Ranked: true}); err != nil {
		t.Errorf("the orchestrator's follow-up to its child: %v", err)
	}
	_, err = h.Threads().CreateChild(context.Background(), threads.ChildOptions{Parent: o.ID, Task: "keep working", Title: "Too much", Access: thread.Full, Where: threads.WhereFolder})
	if err == nil || err.Error() != "A thread with supervised access cannot start a child with full access" {
		t.Errorf("a Full child of a Supervised grant: %v", err)
	}
}

func TestOrchestratorStaysRead(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	o := orchestrator(t, h)
	for _, access := range []string{"supervised", "full"} {
		if err := h.SetAccess(o.ID, access); err == nil || err.Error() != "An orchestrator stays Read" {
			t.Errorf("SetAccess %s: %v", access, err)
		}
	}
	if got, _ := h.Thread(o.ID); got.Access != thread.Read {
		t.Errorf("orchestrator = %+v", got)
	}
}

func TestForkOfAnOrchestratorIsOneAndItsSideChatIsNot(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	o := orchestrator(t, h)
	withConversation(t, h, o.ID)
	writeChat(t, h, o.ID, oneReply...)

	fork, err := h.ForkThread(o.ID, "r1b")
	if err != nil {
		t.Fatal(err)
	}
	if fork.Access != thread.Read || fork.Grant != thread.Supervised || fork.Pin != "" {
		t.Errorf("fork = %+v", fork)
	}
	isOrchestrator(t, h, fork.ID)

	side := sideChat(t, h, o.ID)
	if side.Access != thread.Read || side.Grant != "" || runsPlanOnly(t, h, side.ID) {
		t.Errorf("side chat = %+v", side)
	}
	if prompt := systemPrompt(t, h, side.ID); strings.Contains(prompt, prompts.Orchestrator("supervised", "AskUserQuestion")) || !strings.Contains(prompt, prompts.Read()) {
		t.Errorf("the side chat's system prompt = %s", prompt)
	}
}
