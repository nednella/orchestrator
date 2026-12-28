package threads_test

import (
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/nednella/orchestrator/desktop/internal/apptest"
	"github.com/nednella/orchestrator/desktop/threads"
	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/claude"
	"github.com/nednella/orchestrator/internal/bus"
)

// otherAgent is an agent beside Claude: it runs as the stand-in claude does, and its models' ids start with its name.
type otherAgent struct{ claude.Provider }

func (otherAgent) Name() string  { return "other" }
func (otherAgent) Label() string { return "Other" }

func (o otherAgent) Models() []agent.Model {
	models := o.Provider.Models()
	for i := range models {
		models[i].ID = "other/" + models[i].ID
	}
	return models
}

func (o otherAgent) ValidModel(model, effort string) error {
	return agent.CheckModel("Other", o.Models(), model, effort)
}

func (o otherAgent) Fill(_ string, l agent.Launch) agent.Launch { return l }

func (o otherAgent) Command(l agent.Launch) []string {
	l.Model = strings.TrimPrefix(l.Model, "other/")
	return o.Provider.Command(l)
}

func withOther(t *testing.T) *apptest.Harness {
	t.Helper()
	return apptest.NewWith(t, apptest.Options{OtherAgent: otherAgent{}})
}

func providerTag(t *testing.T, h *apptest.Harness, id string) string {
	t.Helper()
	out, err := exec.Command("tmux", "-L", h.Socket, "show-options", "-qv", "-t", "="+id+":", "@orchestrator-provider").CombinedOutput()
	if err != nil {
		t.Fatalf("reading the tag of %s: %v: %s", id, err, out)
	}
	return strings.TrimSpace(string(out))
}

// wantProvider checks every place that keeps the thread's agent, and the agents its hosts were told to run.
func wantProvider(t *testing.T, h *apptest.Harness, id, want string, runs int) {
	t.Helper()
	if got := providerTag(t, h, id); got != want {
		t.Errorf("thread %s has the tag %q, want %q", id, got, want)
	}
	if rec, err := bus.ReadState(h.State, id); err != nil || rec.Provider != want {
		t.Errorf("thread %s has the provider %q in its state file, %v; want %q", id, rec.Provider, err, want)
	}
	eventually(t, "the thread's hosts", func() bool { return len(h.HostAgents(t, id)) >= runs })
	if got := h.HostAgents(t, id); !slices.Equal(got, slices.Repeat([]string{want}, runs)) {
		t.Errorf("the hosts of thread %s ran %q, want %q %d times", id, got, want, runs)
	}
}

func TestAThreadKeepsTheAgentOfItsModel(t *testing.T) {
	t.Parallel()
	h := withOther(t)
	plain, err := h.StartThreadWith("plain", "", "opus", "")
	if err != nil {
		t.Fatal(err)
	}
	wantProvider(t, h, plain.ID, "claude", 1)

	s, err := h.StartThreadWith("work", "", "other/opus", "high")
	if err != nil {
		t.Fatal(err)
	}
	wantProvider(t, h, s.ID, "other", 1)
	if args := claudeArgs(t, h, s.ID); !slices.Contains(args, "opus") || slices.Contains(args, "other/opus") {
		t.Errorf("the agent runs with %q, want its own name of the model", args)
	}

	withConversation(t, h, s.ID)
	writeChat(t, h, s.ID, oneReply...)
	fork, err := h.ForkThread(s.ID, "r1b")
	if err != nil {
		t.Fatal(err)
	}
	wantProvider(t, h, fork.ID, "other", 1)
	side, err := h.SideChatStart(s.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	wantProvider(t, h, side.ID, "other", 1)
	h.App.Stop()

	second := h.Restart(t)
	if err := second.SettleThread(s.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the thread asleep", func() bool { return stateOf(second, s.ID) == "settled" })
	if _, err := second.WakeThread(s.ID); err != nil {
		t.Fatal(err)
	}
	wantProvider(t, second, s.ID, "other", 2)
}

func TestAThreadWithNoAgentRecordedRunsClaude(t *testing.T) {
	t.Parallel()
	h := withOther(t)
	s, err := h.StartThread("old", "")
	if err != nil {
		t.Fatal(err)
	}
	withConversation(t, h, s.ID)
	writeChat(t, h, s.ID, oneReply...)
	h.App.Stop()
	tmuxRun(t, h, "set-option", "-u", "-t", "="+s.ID+":", "@orchestrator-provider")
	rec, err := bus.ReadState(h.State, s.ID)
	if err != nil || rec.Provider != "claude" {
		t.Fatalf("the state file has the provider %q, %v; want claude", rec.Provider, err)
	}
	rec.Provider = ""
	if err := bus.WriteState(h.State, rec); err != nil {
		t.Fatal(err)
	}

	second := h.Restart(t)
	eventually(t, "the thread after the restart", func() bool { return stateOf(second, s.ID) == "idle" })
	if _, err := second.ForkThread(s.ID, "r1b"); err != nil {
		t.Errorf("fork of a thread with no agent recorded: %v", err)
	}
	if err := second.SettleThread(s.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the thread asleep", func() bool { return stateOf(second, s.ID) == "settled" })
	if _, err := second.WakeThread(s.ID); err != nil {
		t.Fatal(err)
	}
	wantProvider(t, second, s.ID, "claude", 2)
}

func TestAModelOfAnUnknownAgentIsRefused(t *testing.T) {
	t.Parallel()
	h := withOther(t)
	const want = `model "nobody/opus" is for the agent "nobody", which orchestrator does not run`
	if _, err := h.StartThreadWith("work", "", "nobody/opus", ""); err == nil || err.Error() != want {
		t.Errorf("start = %v, want %q", err, want)
	}
	if list := h.Threads().List(); len(list) != 0 {
		t.Errorf("list = %+v, want nothing", list)
	}
}

// Not parallel: it puts a fake tmux on the process PATH.
func TestARetriedStartKeepsItsAgent(t *testing.T) {
	h := withOther(t)
	repoFixture(t, h)
	tmux := newFakeTmux(t)
	tmux.fail(t, "new", true)
	s, err := h.StartThreadWith("work", "hello", "other/opus", "")
	if err == nil {
		t.Fatalf("the start did not fail: %+v", s)
	}
	rows := h.Threads().List()
	if len(rows) != 1 || rows[0].Start != threads.StartFailed {
		t.Fatalf("rows = %+v, want one failed start", rows)
	}
	id := rows[0].ID
	h.App.Stop()

	second := h.Restart(t)
	tmux.fail(t, "new", false)
	if err := second.RetryThreadStart(id); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the retry to start the thread", func() bool {
		row, _ := second.Thread(id)
		return row.Start == ""
	})
	wantProvider(t, second, id, "other", 1)
}

// An app killed between two tags leaves the session with only the first, as a tag and a kill that fail do here.
// Not parallel: it puts a fake tmux on the process PATH.
func TestASessionWithoutItsAgentIsNoThread(t *testing.T) {
	h := withOther(t)
	repoFixture(t, h)
	tmux := newFakeTmux(t)
	tmux.fail(t, "provider", true)
	tmux.fail(t, "kill", true)
	if s, err := h.StartThreadWith("work", "hello", "other/opus", ""); err == nil {
		t.Fatalf("the start did not fail: %+v", s)
	}
	h.App.Stop()

	second := h.Restart(t)
	rows := second.Threads().List()
	if len(rows) != 1 || rows[0].Start != threads.StartFailed {
		t.Errorf("rows = %+v, want only the failed start", rows)
	}
}
