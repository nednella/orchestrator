package threads_test

import (
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/nednella/orchestrator/desktop/internal/apptest"
	"github.com/nednella/orchestrator/desktop/threads"
	"github.com/nednella/orchestrator/internal/agent/claude"
	"github.com/nednella/orchestrator/internal/bus"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/thread"
)

func withOther(t *testing.T) *apptest.Harness {
	t.Helper()
	return apptest.NewWith(t, apptest.Options{OtherAgent: &apptest.OtherAgent{Can: claude.Provider{}.Capabilities()}})
}

func TestEachAgentStatesItsModels(t *testing.T) {
	t.Parallel()
	h := withOther(t)
	list := h.Agents()
	var names []string
	for _, a := range list {
		names = append(names, a.Provider)
	}
	if !slices.Equal(names, []string{"claude", "agy", "codex", "other"}) || list[0].Label != "Claude" || !list[0].Capabilities.FastMode {
		t.Fatalf("agents = %+v, want claude, agy, codex and then other", list)
	}
	ids := func(provider string) (ids []string) {
		models, err := h.Models(provider)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range models {
			ids = append(ids, m.ID)
		}
		return ids
	}
	claudes := ids("claude")
	if want := []string{"fable", "opus", "claude-opus-5-5", "sonnet", "claude-sonnet-5-5", "haiku"}; !slices.Equal(claudes, want) {
		t.Errorf("claude's models = %q, want %q", claudes, want)
	}
	if others := ids("other"); len(others) != len(claudes) || others[2] != "other/claude-opus-5-5" {
		t.Errorf("the other agent's models = %q", others)
	}
	if neons := ids("agy"); !slices.Equal(neons, []string{"agy/gemini-4-neon", "agy/claude-opus-5-5"}) {
		t.Errorf("agy's models = %q", neons)
	}
	if lunas := ids("codex"); !slices.Equal(lunas, []string{"codex/gpt-6-luna", "codex/gpt-5.6-luna"}) {
		t.Errorf("codex's models = %q", lunas)
	}
}

func TestAnAgentThatCannotGiveItsModelsIsNotOneWithNone(t *testing.T) {
	t.Parallel()
	h := apptest.NewWith(t, apptest.Options{OtherAgent: &apptest.OtherAgent{NoModels: errors.New("signed out")}})
	if models, err := h.Models("other"); err == nil || err.Error() != "Other did not give its models" {
		t.Errorf("Models(other) = %v, %v", models, err)
	}
	if models, err := h.Models("claude"); err != nil || len(models) == 0 {
		t.Errorf("Models(claude) = %v, %v", models, err)
	}
}

func TestAThreadRunsOnlyAtAnEffortItsModelTakes(t *testing.T) {
	t.Parallel()
	h := apptest.NewWith(t, apptest.Options{OtherAgent: &apptest.OtherAgent{Effort: "high"}})
	if got := h.DefaultModel("other/haiku"); got.Effort != "" {
		t.Errorf("the default effort of other/haiku = %q, want none", got.Effort)
	}
	high, err := h.StartThreadWith("high", "", "other/opus", "")
	if err != nil {
		t.Fatal(err)
	}
	if args := claudeArgs(t, h, high.ID); high.Effort != "high" || !slices.Contains(args, "--effort") {
		t.Errorf("a thread on other/opus has the effort %q and runs with %q, want high", high.Effort, args)
	}
	low, err := h.StartThreadWith("low", "", "other/haiku", "")
	if err != nil {
		t.Fatal(err)
	}
	if args := claudeArgs(t, h, low.ID); low.Effort != "" || slices.Contains(args, "--effort") {
		t.Errorf("a thread on other/haiku has the effort %q and runs with %q, want none", low.Effort, args)
	}
	if err := h.SetEffort(low.ID, "high"); err == nil || err.Error() != `other/haiku takes an effort of low, not "high"` {
		t.Errorf("SetEffort high = %v", err)
	}
	if err := h.SetEffort(low.ID, "low"); err != nil {
		t.Errorf("SetEffort low = %v", err)
	}
}

func TestAThreadOnAModelItsAgentDoesNotKnowChangesItsEffort(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s, err := h.StartThreadWith("work", "", "opus", "")
	if err != nil {
		t.Fatal(err)
	}
	h.App.Stop()
	tmuxRun(t, h, "set-option", "-t", "="+s.ID+":", "@orchestrator-model", "retired")
	second := h.Restart(t)
	eventually(t, "the thread on its new model", func() bool {
		row, _ := second.Thread(s.ID)
		return row.Model == "retired"
	})
	if err := second.SetEffort(s.ID, "low"); err != nil {
		t.Errorf("SetEffort low = %v", err)
	}
	if err := second.SetEffort(s.ID, "hgih"); err == nil {
		t.Error("SetEffort hgih = nil, want an error")
	}
}

func providerTag(t *testing.T, h *apptest.Harness, id string) string {
	t.Helper()
	out, err := exec.Command("tmux", "-L", h.Socket, "show-options", "-qv", "-t", "="+id+":", "@orchestrator-provider").CombinedOutput()
	if err != nil {
		t.Fatalf("reading the tag of %s: %v: %s", id, err, out)
	}
	return strings.TrimSpace(string(out))
}

// startedAgents are the agents the thread's runs were hosted as, oldest first, from its chat log.
func startedAgents(t *testing.T, h *apptest.Harness, id string) (names []string) {
	t.Helper()
	path, _ := hostFiles(h, id)
	starts, err := chat.ReadLog(path, 0, chat.KindStart)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range starts {
		names = append(names, e.Provider)
	}
	return names
}

// wantProvider checks every place that keeps the thread's agent, and the agents its hosts ran.
func wantProvider(t *testing.T, h *apptest.Harness, id, want string, runs int) {
	t.Helper()
	if got := providerTag(t, h, id); got != want {
		t.Errorf("thread %s has the tag %q, want %q", id, got, want)
	}
	if rec, err := bus.ReadState(h.State, id); err != nil || rec.Provider != want {
		t.Errorf("thread %s has the provider %q in its state file, %v; want %q", id, rec.Provider, err, want)
	}
	eventually(t, "the thread's hosts", func() bool { return len(startedAgents(t, h, id)) >= runs })
	if got := startedAgents(t, h, id); !slices.Equal(got, slices.Repeat([]string{want}, runs)) {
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

func TestAnAgentThatNamesNoTranscriptKeepsItsConversation(t *testing.T) {
	t.Parallel()
	h := withOther(t)
	s, err := h.StartThreadWith("work", "hello", "other/opus", "")
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the agent's reply", func() bool {
		rec, _ := bus.ReadState(h.State, s.ID)
		return rec.Conversation != "" && stateOf(h, s.ID) == "idle"
	})
	rec, err := bus.ReadState(h.State, s.ID)
	if err != nil || rec.Transcript != "" {
		t.Fatalf("the state file has the transcript %q, %v; want none", rec.Transcript, err)
	}
	resumes := func(id string) {
		t.Helper()
		eventually(t, "thread "+id+" to resume the conversation", func() bool {
			args := h.Args(t, id)
			i := slices.Index(args, "--resume")
			return i >= 0 && args[i+1] == rec.Conversation
		})
	}
	writeChat(t, h, s.ID, oneReply...)
	fork, err := h.ForkThread(s.ID, "r1b")
	if err != nil {
		t.Fatal(err)
	}
	resumes(fork.ID)
	side, err := h.SideChatStart(s.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	resumes(side.ID)
	if err := h.SettleThread(s.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the thread asleep", func() bool { return stateOf(h, s.ID) == "settled" })
	if _, err := h.WakeThread(s.ID); err != nil {
		t.Fatal(err)
	}
	resumes(s.ID)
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
	tmux.fail(t, "slow-new", true)
	if err := second.RetryThreadStart(id); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the step that starts the agent", func() bool {
		row, _ := second.Thread(id)
		return row.Detail == "Starting Other"
	})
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
	if len(rows) != 1 || rows[0].Start != threads.StartFailed || rows[0].Provider != "other" {
		t.Errorf("rows = %+v, want the failed start of other", rows)
	}
}

func TestAFeatureTheAgentLacksIsRefused(t *testing.T) {
	t.Parallel()
	h := apptest.NewWith(t, apptest.Options{OtherAgent: &apptest.OtherAgent{}})
	repoFixture(t, h)
	if _, err := h.NewThreadFast("fast", "other/opus", "", true); err == nil || err.Error() != "Other has no fast mode" {
		t.Errorf("a start in fast mode = %v", err)
	}
	s, err := h.StartThreadWith("work", "", "other/opus", "")
	if err != nil {
		t.Fatal(err)
	}
	withConversation(t, h, s.ID)
	writeChat(t, h, s.ID, oneReply...)

	row, _ := h.Thread(s.ID)
	if want := (threads.Agent{Provider: "other", Label: "Other"}); row.Agent != want {
		t.Errorf("the row's agent = %+v, want %+v", row.Agent, want)
	}
	if err := h.SetFast(s.ID, true); err == nil || err.Error() != "Other has no fast mode" {
		t.Errorf("SetFast = %v", err)
	}
	if _, err := h.ForkThread(s.ID, "r1b"); err == nil || err.Error() != "Other cannot fork a conversation" {
		t.Errorf("fork = %v", err)
	}
	if _, err := h.SideChatStart(s.ID, ""); err == nil || err.Error() != "Other cannot start side chats" {
		t.Errorf("side chat = %v", err)
	}
	const noRewind = "Other cannot rewind a conversation"
	if off := h.RewindOff(s.ID); off != noRewind {
		t.Errorf("RewindOff = %q, want %q", off, noRewind)
	}
	if _, err := h.RewindTo(s.ID, "u1", false); err == nil || err.Error() != noRewind {
		t.Errorf("RewindTo = %v", err)
	}
	if offer := h.RewindFilesOffer(s.ID); !offer.Offered || offer.Reason != "Other cannot rewind files" {
		t.Errorf("RewindFilesOffer = %+v", offer)
	}
}

func TestFullAccessWithNoRestartGoesToTheRunningHost(t *testing.T) {
	t.Parallel()
	h := apptest.NewWith(t, apptest.Options{OtherAgent: &apptest.OtherAgent{}})
	s, err := h.StartThreadWith("work", "", "other/opus", "")
	if err != nil {
		t.Fatal(err)
	}
	wantProvider(t, h, s.ID, "other", 1)
	if err := h.SetAccess(s.ID, "full"); err != nil {
		t.Fatal(err)
	}
	if row, _ := h.Thread(s.ID); row.Access != thread.Full {
		t.Errorf("access = %s, want full", row.Access)
	}
	wantProvider(t, h, s.ID, "other", 1)
}
