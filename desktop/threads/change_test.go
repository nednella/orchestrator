package threads_test

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nednella/orchestrator/desktop/internal/apptest"
	"github.com/nednella/orchestrator/desktop/threads"
	"github.com/nednella/orchestrator/internal/activity"
	"github.com/nednella/orchestrator/internal/bus"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/prompts"
)

// startClaude starts a Claude thread with a prompt that is answered, whose conversation is written as claude writes it.
func startClaude(t *testing.T, h *apptest.Harness, prompt, access string) threads.Thread {
	t.Helper()
	s, err := h.NewThread("work", "", "haiku", "medium", access)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the start of claude's host", func() bool { rec, _ := bus.ReadState(h.State, s.ID); return rec.Observed > 0 })
	converse(t, h, s.ID, "claude-1", prompt)
	return s
}

// converse sends the text to the thread's claude, which calls its conversation session and writes it to its transcript.
func converse(t *testing.T, h *apptest.Harness, id, session, text string) chat.Event {
	t.Helper()
	h.ConverseAs(t, id, session)
	reply := tell(t, h, id, text)
	inits := logged(t, h, id, chat.KindInit)
	last := inits[len(inits)-1]
	appendLines(t, h.Threads().TranscriptPath("claude", last.Origin, mkdirOf(t, h, last)))
	return reply
}

// mkdirOf makes the folder of the transcript of the conversation e names, and returns that conversation.
func mkdirOf(t *testing.T, h *apptest.Harness, e chat.Event) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(h.Threads().TranscriptPath("claude", e.Origin, e.ID)), 0o700); err != nil {
		t.Fatal(err)
	}
	return e.ID
}

func change(t *testing.T, h *apptest.Harness, id, model string) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- h.SetModel(id, model) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("SetModel(%s) = %v", model, err)
		}
	case <-time.After(time.Minute):
		t.Fatalf("SetModel(%s) did not end", model)
	}
}

// lastPrompt is the last message the thread's agy got.
func lastPrompt(t *testing.T, h *apptest.Harness, id string) string {
	t.Helper()
	return params(t, h, id, "session/prompt")
}

// lastLine is the last message the thread's claude got.
func lastLine(t *testing.T, h *apptest.Harness, id string) string {
	t.Helper()
	lines := userLines(t, h, id)
	if len(lines) == 0 {
		t.Fatal("claude got no message")
	}
	return lines[len(lines)-1]
}

const historyMark = "--- start of the earlier chat "

func wantHistory(t *testing.T, got string, holds ...string) {
	t.Helper()
	for _, want := range append([]string{historyMark}, holds...) {
		if !strings.Contains(got, want) {
			t.Errorf("the message lacks %q: %s", want, got)
		}
	}
}

func noHistory(t *testing.T, got string) {
	t.Helper()
	if strings.Contains(got, historyMark) {
		t.Errorf("the message holds the earlier chat again: %s", got)
	}
}

// runsOf are the agents of the thread's runs, each with "*" when it began a conversation after a change of agent.
func runsOf(t *testing.T, h *apptest.Harness, id string) (runs []string) {
	t.Helper()
	for _, e := range logged(t, h, id, chat.KindStart) {
		run := e.Provider
		if e.Fresh {
			run += "*"
		}
		runs = append(runs, run)
	}
	return runs
}

// wantAgent checks the agent and the model the thread has, and that no change of it is left open.
func wantAgent(t *testing.T, h *apptest.Harness, id, provider, model string) {
	t.Helper()
	row, _ := h.Thread(id)
	rec, err := bus.ReadState(h.State, id)
	if err != nil {
		t.Fatal(err)
	}
	if row.Provider != provider || row.Model != model || rec.Provider != provider || rec.Model != model {
		t.Errorf("the row has %s %s and the state file %s %s, want %s %s", row.Provider, row.Model, rec.Provider, rec.Model, provider, model)
	}
	if rec.Before != nil {
		t.Errorf("the state file still holds the run before the change: %+v", rec.Before)
	}
}

func TestAThreadChangesItsAgent(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	repoFixture(t, h)
	s := startClaude(t, h, "the word is plum", "supervised")
	was, _ := h.Thread(s.ID)

	change(t, h, s.ID, neon)
	wantAgent(t, h, s.ID, "agy", neon)
	row, _ := h.Thread(s.ID)
	if row.N != was.N || row.Title != was.Title || row.Branch != was.Branch || row.Worktree != was.Worktree || row.Access != was.Access || row.State != "idle" {
		t.Errorf("the thread = %+v, want the one it was: %+v", row, was)
	}
	if n := len(h.AgentRequests(t, s.ID, "session/prompt")); n != 0 {
		t.Errorf("agy got %d messages at the change, want none", n)
	}
	start := logged(t, h, s.ID, chat.KindStart)[1]
	if start.Model != neon || start.ProviderLabel != "Antigravity" {
		t.Errorf("the start = %+v, want it to name the agent and the model", start)
	}

	h.App.Stop()
	h = h.Restart(t)
	tell(t, h, s.ID, "second")
	wantHistory(t, lastPrompt(t, h, s.ID), "the word is plum", "done", "second")
	if users := logged(t, h, s.ID, chat.KindUser); users[1].Text != "second" {
		t.Errorf("the chat shows %q, want the message as it was typed", users[1].Text)
	}
	tell(t, h, s.ID, "third")
	noHistory(t, lastPrompt(t, h, s.ID))
	sleep(t, h, s.ID)
	wake(t, h, s.ID)
	tell(t, h, s.ID, "fourth")
	noHistory(t, lastPrompt(t, h, s.ID))
	if n := len(h.AgentRequests(t, s.ID, "session/new")); n != 1 {
		t.Errorf("agy began %d sessions, want 1", n)
	}

	change(t, h, s.ID, "haiku")
	wantAgent(t, h, s.ID, "claude", "haiku")
	if args := h.Args(t, s.ID); slices.Contains(args, "--resume") {
		t.Errorf("claude started with %q, want a new conversation", args)
	}
	converse(t, h, s.ID, "claude-2", "fifth")
	wantHistory(t, lastLine(t, h, s.ID), "the word is plum", "You said: third", "fourth", "fifth")
	sleep(t, h, s.ID)
	wake(t, h, s.ID)
	eventually(t, "claude resuming its second conversation", resumes(t, h, s.ID, "claude-2"))
	tell(t, h, s.ID, "sixth")
	noHistory(t, lastLine(t, h, s.ID))
	if got, want := runsOf(t, h, s.ID), []string{"claude", "agy*", "agy", "claude*", "claude"}; !slices.Equal(got, want) {
		t.Errorf("the runs = %q, want %q", got, want)
	}
}

func TestAnAsleepThreadChangesItsAgentAndWakes(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startAgy(t, h, "one", "read")
	said(t, h, s.ID, "You said: one")
	sleep(t, h, s.ID)
	change(t, h, s.ID, "opus")
	wantAgent(t, h, s.ID, "claude", "opus")
	converse(t, h, s.ID, "claude-1", "two")
	wantHistory(t, lastLine(t, h, s.ID), "You said: one", "two")
	if args := h.Args(t, s.ID); !slices.Contains(args, "plan") {
		t.Errorf("claude started with %q, want the thread's access, read", args)
	}
}

func TestAnAgentThatDoesNotStartLeavesTheThreadAsItWas(t *testing.T) {
	t.Parallel()
	h := apptest.NewWith(t, apptest.Options{PathWithout: []string{"agy"}})
	s := startClaude(t, h, "one", "supervised")
	asleep := startClaude(t, h, "one", "supervised")
	sleep(t, h, asleep.ID)
	for name, tt := range map[string]struct {
		vars map[string]string
		why  string
	}{
		"too old":    {map[string]string{"FAKE_AGY_VERSION": "1.0.0"}, "1.0.0"},
		"signed out": {map[string]string{"FAKE_AGY_REFUSES": `session/new {"code":-32000,"message":"Authentication required"}`}, "sign"},
	} {
		h.AgyAs(t, tt.vars)
		for _, id := range []string{s.ID, asleep.ID} {
			state := stateOf(h, id)
			err := h.SetModel(id, neon)
			if err == nil || !strings.HasPrefix(err.Error(), "Antigravity did not start, so this thread stays on Claude: ") || !strings.Contains(err.Error(), tt.why) {
				t.Errorf("%s: SetModel = %v", name, err)
			}
			wantAgent(t, h, id, "claude", "haiku")
			if row, _ := h.Thread(id); row.Effort != "medium" || string(row.State) != state {
				t.Errorf("%s: the thread = %s %s, want medium %s", name, row.Effort, row.State, state)
			}
		}
		eventually(t, "claude resuming its conversation", resumes(t, h, s.ID, "claude-1"))
	}
	tell(t, h, s.ID, "two")
	noHistory(t, lastLine(t, h, s.ID))

	if err := os.Remove(filepath.Join(h.ClaudeDir(), "agy")); err != nil {
		t.Fatal(err)
	}
	runs := len(runsOf(t, h, s.ID))
	if err := h.SetModel(s.ID, neon); err == nil || !strings.Contains(err.Error(), "agy is not installed") {
		t.Errorf("SetModel with no agy = %v", err)
	}
	if got := len(runsOf(t, h, s.ID)); got != runs {
		t.Errorf("a missing agy stopped the thread")
	}
}

func TestABusyThreadKeepsItsAgent(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	for message, want := range map[string]string{
		"work":       "Change the model when the turn ends",
		"ask":        "Change the model when the turn ends",
		"background": "Change the model when the subagents end",
	} {
		s, err := h.NewThread("work", message, "haiku", "", "supervised")
		if err != nil {
			t.Fatal(err)
		}
		eventually(t, "the thread busy with "+message, func() bool {
			row, _ := h.Thread(s.ID)
			return message == "background" && row.Subagents > 0 && row.State == "working" && turnEnds(h, s.ID) == 1 || message != "background" && (row.State == "waiting" || message == "work" && len(logged(t, h, s.ID, chat.KindInit)) > 0)
		})
		for _, model := range []string{neon, "opus"} {
			if err := h.SetModel(s.ID, model); err == nil || err.Error() != want {
				t.Errorf("%s: SetModel(%s) = %v, want %q", message, model, err, want)
			}
		}
		if got := runsOf(t, h, s.ID); !slices.Equal(got, []string{"claude"}) {
			t.Errorf("%s: the runs = %q", message, got)
		}
	}
	idle := startClaude(t, h, "one", "supervised")
	for model, want := range map[string]string{"": "Pick a model", "nobody/x": `model "nobody/x" is for the agent "nobody", which orchestrator does not run`} {
		if err := h.SetModel(idle.ID, model); err == nil || err.Error() != want {
			t.Errorf("SetModel(%q) = %v, want %q", model, err, want)
		}
	}
}

// gate has the stand-in agy wait at its start until open is called.
func gate(t *testing.T, h *apptest.Harness) (open func()) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gate")
	h.AgyAs(t, map[string]string{"FAKE_AGY_GATED": "1", "FAKE_AGY_GATE": path})
	return func() {
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// changing starts a change of the thread to agy, which waits at the gate, and gives the channel its error comes on.
func changing(t *testing.T, h *apptest.Harness, id string) chan error {
	t.Helper()
	done := make(chan error, 1)
	asked := len(h.AgentRequests(t, id, "initialize"))
	go func() { done <- h.SetModel(id, neon) }()
	eventually(t, "agy asked for its session", func() bool { return len(h.AgentRequests(t, id, "initialize")) > asked })
	return done
}

func TestWhatComesDuringAChangeOfAgentWaitsForIt(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	repoFixture(t, h)
	s := startClaude(t, h, "one", "supervised")
	other := startClaude(t, h, "one", "supervised")
	open := gate(t, h)
	done := changing(t, h, s.ID)

	for what, err := range map[string]error{"SetAccess": h.Threads().SetAccess(other.ID, "read"), "SetEffort": h.SetEffort(other.ID, "high")} {
		if err != nil {
			t.Errorf("%s of another thread = %v", what, err)
		}
	}
	for what, err := range map[string]error{"SetEffort": h.SetEffort(s.ID, "high"), "SetAccess": h.SetAccess(s.ID, "read"), "SetModel": h.SetModel(s.ID, "haiku")} {
		if err == nil || err.Error() != "Wait until the change of the model ends" {
			t.Errorf("%s during the change = %v", what, err)
		}
	}
	if err := h.Cleanup(s.ID, false); err == nil {
		t.Error("a clean-up ran during the change")
	}
	if msg, err := h.Threads().Tell(s.ID, threads.Told{From: other.ID, Text: "told"}); err != nil || msg != "" {
		t.Errorf("Tell = %q, %v, want the message held", msg, err)
	}
	sent := make(chan error, 1)
	go func() { _, err := h.ChatSend(s.ID, "typed"); sent <- err }()
	select {
	case err := <-sent:
		t.Fatalf("ChatSend = %v before the change ended", err)
	case <-time.After(300 * time.Millisecond):
	}
	open()
	for what, ch := range map[string]chan error{"SetModel": done, "ChatSend": sent} {
		if err := <-ch; err != nil {
			t.Errorf("%s = %v", what, err)
		}
	}
	eventually(t, "both messages answered", func() bool { return len(logged(t, h, s.ID, chat.KindUser)) == 3 && stateOf(h, s.ID) == "idle" })
	prompts := h.AgentRequests(t, s.ID, "session/prompt")
	with := 0
	for _, p := range prompts {
		if strings.Contains(string(p.Params), historyMark) {
			with++
		}
	}
	if with != 1 || !strings.Contains(string(prompts[0].Params), historyMark) {
		t.Errorf("%d of %d messages held the earlier chat, want the first alone", with, len(prompts))
	}
	if n := len(logged(t, h, s.ID, chat.KindUnsent)); n != 0 {
		t.Errorf("%d messages were lost", n)
	}
}

func TestANewAgentGetsAMessageThatAStopOvertookOnce(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startAgy(t, h, "one, keep working", "supervised")
	eventually(t, "the turn", func() bool { return stateOf(h, s.ID) == "working" })
	if _, err := h.ChatSend(s.ID, "two"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the message that joins", func() bool { return len(h.AgentRequests(t, s.ID, "session/prompt")) == 2 })
	if err := h.Interrupt(s.ID); err != nil {
		t.Fatal(err)
	}
	over := prompts.StoppedOver()
	said(t, h, s.ID, "You said: "+over)
	eventually(t, "the thread idle", func() bool { return stateOf(h, s.ID) == "idle" })

	change(t, h, s.ID, "haiku")
	converse(t, h, s.ID, "claude-1", "three")
	chatLog, _ := hostFiles(h, s.ID)
	events, err := chat.ReadLog(chatLog, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := "[user]\none, keep working\n\n[agent]\nWorking\n\n[user]\ntwo\n\n[agent]\nYou said: " + over
	if got, _ := chat.History(events[:chat.Began(events, "claude")], chat.HistoryMost); got != want {
		t.Errorf("the earlier chat = %q, want %q", got, want)
	}
	wantHistory(t, lastLine(t, h, s.ID), "[user]\\ntwo\\n", "three")
}

func TestASleepOrADeleteDuringAChangeOfAgent(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	slept := startClaude(t, h, "one", "supervised")
	deleted := startClaude(t, h, "one", "supervised")
	open := gate(t, h)
	done := changing(t, h, slept.ID)
	if err := h.SettleThread(slept.ID); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil || err.Error() != "Antigravity did not start, so this thread stays on Claude: it was put to sleep" {
		t.Errorf("SetModel of a thread put to sleep = %v", err)
	}
	wantAgent(t, h, slept.ID, "claude", "haiku")
	if got := stateOf(h, slept.ID); got != "settled" {
		t.Errorf("the thread is %s, want it asleep", got)
	}
	wake(t, h, slept.ID)
	eventually(t, "claude resuming its conversation", resumes(t, h, slept.ID, "claude-1"))

	done = changing(t, h, deleted.ID)
	if err := h.DeleteThread(deleted.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil {
		t.Error("SetModel of a deleted thread gave no error")
	}
	if rec, _ := bus.ReadState(h.State, deleted.ID); rec.Thread != "" || stateOf(h, deleted.ID) != "missing" {
		t.Errorf("the deleted thread came back: %+v", rec)
	}
	open()
}

func TestASleepDuringAChangeOfAgentDropsThePRUpdatesHeld(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	repoFixture(t, h)
	s := startIssueThread(h, t, 12)
	h.GH.SetPR(prJSON("OPEN", false, "[]", 0, 0))
	h.RefreshPRs()
	converse(t, h, s.ID, "claude-1", "one")
	eventually(t, "the thread idle", func() bool { return stateOf(h, s.ID) == "idle" })
	open := gate(t, h)
	defer open()
	done := changing(t, h, s.ID)
	h.GH.SetPR(prJSON("OPEN", false, "[]", 1, 0))
	h.RefreshPRs()
	if err := h.SettleThread(s.ID); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil {
		t.Error("SetModel of a thread put to sleep gave no error")
	}
	runs := len(runsOf(t, h, s.ID))
	h.Threads().Refresh()
	time.Sleep(500 * time.Millisecond)
	if got := stateOf(h, s.ID); got != "settled" || len(runsOf(t, h, s.ID)) != runs {
		t.Errorf("the thread is %s after %d runs more, want it asleep", got, len(runsOf(t, h, s.ID))-runs)
	}
}

func TestAQuitDuringAChangeOfAgent(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		live           bool          // whether agy still runs as the app comes back
		ago            time.Duration // how old the state file is by then
		provider, mark string
	}{
		"agy opens later":           {true, 0, "agy", neon},
		"agy ends just before":      {false, 0, "claude", "haiku"},
		"agy ended a minute before": {false, time.Minute, "claude", "haiku"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := apptest.New(t)
			s := startClaude(t, h, "one", "supervised")
			open := gate(t, h)
			done := changing(t, h, s.ID)
			h.App.Stop()
			if err := <-done; err == nil {
				t.Error("SetModel gave no error at the quit")
			}
			if rec, _ := bus.ReadState(h.State, s.ID); rec.Before == nil || rec.Before.Conversation != "claude-1" {
				t.Fatalf("the state file holds %+v, want the run to go back to", rec.Before)
			}
			if !tt.live {
				if err := exec.Command("tmux", "-L", h.Socket, "kill-session", "-t", "="+s.ID).Run(); err != nil {
					t.Fatal(err)
				}
				rec, _ := bus.ReadState(h.State, s.ID)
				rec.At = rec.At.Add(-tt.ago)
				if err := bus.WriteState(h.State, rec); err != nil {
					t.Fatal(err)
				}
			}
			h = h.Restart(t)
			if tt.live {
				open()
			}
			eventually(t, "the change ended", func() bool { rec, _ := bus.ReadState(h.State, s.ID); return rec.Before == nil })
			wantAgent(t, h, s.ID, tt.provider, tt.mark)
			if tt.live {
				tell(t, h, s.ID, "two")
				wantHistory(t, lastPrompt(t, h, s.ID), "one", "two")
				return
			}
			tell(t, h, s.ID, "two")
			noHistory(t, lastLine(t, h, s.ID))
			eventually(t, "claude resuming its conversation", resumes(t, h, s.ID, "claude-1"))
		})
	}
}

func TestForksAndEditsStayInTheAgentsConversation(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startAgy(t, h, "one", "supervised")
	said(t, h, s.ID, "You said: one")
	old := logged(t, h, s.ID, chat.KindMessage)[0]
	change(t, h, s.ID, "haiku")
	converse(t, h, s.ID, "claude-1", "two")
	change(t, h, s.ID, neon)

	const early = "This reply is from before the thread changed to Antigravity, so a fork cannot start there"
	if _, err := h.ForkThread(s.ID, old.UUID); err == nil || err.Error() != "This thread has no conversation to fork yet" && err.Error() != early {
		t.Errorf("a fork before the agent's first message = %v", err)
	}
	if _, err := h.SideChatStart(s.ID, ""); err == nil || err.Error() != "Side chats start after the first message." {
		t.Errorf("a side chat before the agent's first reply = %v", err)
	}
	three := tell(t, h, s.ID, "three")
	for _, uuid := range []string{old.UUID} {
		if _, err := h.ForkThread(s.ID, uuid); err == nil || err.Error() != early {
			t.Errorf("a fork at a reply of the earlier run = %v", err)
		}
	}
	users := logged(t, h, s.ID, chat.KindUser)
	for _, m := range users[:2] {
		if _, err := h.RewindTo(s.ID, m.ID, false); err == nil || !strings.Contains(err.Error(), "from before the thread changed to Antigravity") {
			t.Errorf("an edit of %q = %v", m.Text, err)
		}
	}
	tell(t, h, s.ID, "four")

	fork := forkAt(t, h, s.ID, three.UUID)
	if got, want := runsOf(t, h, fork.ID), []string{"agy", "claude*", "agy*", "agy"}; !slices.Equal(got, want) {
		t.Errorf("the fork's runs = %q, want %q", got, want)
	}
	tell(t, h, fork.ID, "five")
	noHistory(t, lastPrompt(t, h, fork.ID))
	if _, err := h.ForkThread(fork.ID, old.UUID); err == nil || err.Error() != early {
		t.Errorf("a fork of the fork at a reply of the earlier run = %v", err)
	}
	side, err := h.SideChatStart(s.ID, "a question")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.SetModel(side.ID, "haiku"); err == nil || err.Error() != "A side chat keeps its agent" {
		t.Errorf("SetModel of a side chat = %v", err)
	}
	change(t, h, fork.ID, "haiku")
	converse(t, h, fork.ID, "claude-9", "six")
	wantHistory(t, lastLine(t, h, fork.ID), "You said: one", "three", "You said: five", "six")

	// The first message after the change taken back: the next one is the conversation's first again.
	users = logged(t, h, s.ID, chat.KindUser)
	if text, err := h.RewindTo(s.ID, users[2].ID, false); err != nil || text != "three" {
		t.Fatalf("RewindTo the first message of the agent = %q, %v", text, err)
	}
	tell(t, h, s.ID, "three again")
	got := lastPrompt(t, h, s.ID)
	wantHistory(t, got, "You said: one", "two", "three again")
	if strings.Contains(got, "four") {
		t.Errorf("the message holds what the edit took back: %s", got)
	}

	change(t, h, s.ID, "haiku")
	if row, _ := h.Thread(side.ID); row.Provider != "agy" || row.State == "settled" {
		t.Errorf("the side chat = %s %s, want it to go on with its agent", row.Provider, row.State)
	}
	if _, err := h.ChatSendWith(s.ID, "seven", side.ID); err != nil {
		t.Errorf("a message with the side chat = %v", err)
	}
}

func TestUsageGoesToTheAgentThatUsedIt(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startClaude(t, h, "one", "supervised")
	transcript := func(session string) string {
		inits := logged(t, h, s.ID, chat.KindInit)
		return h.Threads().TranscriptPath("claude", inits[0].Origin, session)
	}
	line := func(id string, input int64) string {
		return strings.Replace(assistantLine(id, time.Now(), input, 1), "claude-opus-5-5", "claude-haiku-5-5", 1)
	}
	// Written after the turn was counted, so only the count at the change finds it.
	eventually(t, "the first turn counted", func() bool { return stateOf(h, s.ID) == "idle" })
	appendLines(t, transcript("claude-1"), line("msg_1", 1000))
	change(t, h, s.ID, neon)
	usage := func() (got []string) {
		for _, e := range h.Events(t, activity.Usage) {
			if e.Thread == s.ID {
				got = append(got, fmt.Sprintf("%s %s %d", e.Model, e.Effort, e.Tokens.Input))
			}
		}
		return got
	}
	want := []string{"claude-haiku-5-5 medium 1000"}
	check := func(when string) {
		t.Helper()
		eventually(t, "the usage "+when, func() bool { return len(usage()) >= len(want) })
		if got := usage(); !slices.Equal(got, want) {
			t.Errorf("the usage %s = %q, want %q", when, got, want)
		}
	}
	check("at the change")
	wantAgent(t, h, s.ID, "agy", neon)

	tell(t, h, s.ID, "two")
	want = append(want, neon+" high 100")
	check("after agy's turn")
	h.App.Stop()
	h = h.Restart(t)
	change(t, h, s.ID, "haiku")
	converse(t, h, s.ID, "claude-2", "three")
	appendLines(t, transcript("claude-2"), line("msg_2", 30))
	sleep(t, h, s.ID)
	want = append(want, "claude-haiku-5-5  30")
	check("after the second claude")
	eventually(t, "the row's tokens", func() bool { row, _ := h.Thread(s.ID); return row.Tokens == 1000+1+110+30+1 })
}

func TestAnOrchestratorAndAChildChangeTheirAgent(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	repoFixture(t, h)
	parent, err := h.NewOrchestrator("one", "supervised", "n")
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the first reply", func() bool { return turnEnds(h, parent.ID) == 1 && stateOf(h, parent.ID) == "idle" })
	child, err := h.Threads().CreateChild(t.Context(), threads.ChildOptions{Parent: parent.ID, Task: "work", Access: "supervised", Where: threads.WhereWorktree})
	if err != nil {
		t.Fatal(err)
	}
	change(t, h, parent.ID, neon)
	row, _ := h.Thread(parent.ID)
	if row.Access != "read" || row.Grant != "supervised" {
		t.Errorf("the orchestrator = %s with the grant %q, want read and supervised", row.Access, row.Grant)
	}
	if prompt := params(t, h, parent.ID, "session/new"); !strings.Contains(prompt, "orchestrator") || !strings.Contains(prompt, "delegate") {
		t.Errorf("session/new = %s, want the orchestrator's brief", prompt)
	}
	if got := h.Threads().ChildrenOf(parent.ID); !slices.Equal(got, []string{child.ID}) {
		t.Errorf("the children = %q", got)
	}
	if err := h.ChatInterrupt(child.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the child idle", func() bool { return stateOf(h, child.ID) != "working" })
	change(t, h, child.ID, neon)
	if got, _ := h.Thread(child.ID); got.Parent != parent.ID || got.Branch != child.Branch || got.Access != "supervised" {
		t.Errorf("the child = %+v", got)
	}
	if prompt := params(t, h, child.ID, "session/new"); !strings.Contains(prompt, "last reply") {
		t.Errorf("session/new = %s, want what a child is told", prompt)
	}
}

func TestAnotherModelOfTheSameAgentKeepsTheConversation(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startClaude(t, h, "one", "supervised")
	change(t, h, s.ID, "opus")
	wantAgent(t, h, s.ID, "claude", "opus")
	eventually(t, "claude resuming its conversation", resumes(t, h, s.ID, "claude-1"))
	if row, _ := h.Thread(s.ID); row.Effort != "medium" {
		t.Errorf("the effort = %q, want the one it had", row.Effort)
	}
	tell(t, h, s.ID, "two")
	noHistory(t, lastLine(t, h, s.ID))
	wantAgent(t, h, s.ID, "claude", "opus")
	if got := runsOf(t, h, s.ID); !slices.Equal(got, []string{"claude", "claude"}) {
		t.Errorf("the runs = %q", got)
	}
	sleep(t, h, s.ID)
	change(t, h, s.ID, "sonnet")
	wantAgent(t, h, s.ID, "claude", "sonnet")
	if got := stateOf(h, s.ID); got != "settled" {
		t.Errorf("the thread is %s, want it still asleep", got)
	}
	wake(t, h, s.ID)
	eventually(t, "claude awake with sonnet", func() bool { return slices.Contains(h.Args(t, s.ID), "sonnet") })
}

func TestFastModeStaysOnlyWithAModelThatHasIt(t *testing.T) {
	t.Parallel()
	for _, asleep := range []bool{false, true} {
		for model, fast := range map[string]bool{"claude-opus-5-5": true, "sonnet": false} {
			t.Run(fmt.Sprintf("%s, asleep %t", model, asleep), func(t *testing.T) {
				t.Parallel()
				h := apptest.New(t)
				s, err := h.NewThreadFast("fast", "fable", "medium", true)
				if err != nil {
					t.Fatal(err)
				}
				converse(t, h, s.ID, "claude-1", "one")
				if asleep {
					sleep(t, h, s.ID)
				}
				change(t, h, s.ID, model)
				wantAgent(t, h, s.ID, "claude", model)
				eventually(t, "the thread with its effort and the fast mode of the model", flagsAre(h, s.ID, "medium", fast))
				if asleep {
					if got := stateOf(h, s.ID); got != "settled" {
						t.Errorf("the thread is %s, want it still asleep", got)
					}
					wake(t, h, s.ID)
				}
				eventually(t, "claude resuming with the model and its fast mode", func() bool {
					args := h.Args(t, s.ID)
					return resumes(t, h, s.ID, "claude-1")() && slices.Contains(args, model) && strings.Contains(startSettings(args), `"fastMode":true`) == fast
				})
				tell(t, h, s.ID, "two")
			})
		}
	}
}

func TestAChangeOfAgentStopsTheServers(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startClaude(t, h, "one", "supervised")
	port := freePort(t)
	tell(t, h, s.ID, fmt.Sprintf("serve %d", port))
	answers := func() bool {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second)
		if err == nil {
			conn.Close()
		}
		return err == nil
	}
	eventually(t, "the server", answers)
	change(t, h, s.ID, "opus")
	if !answers() {
		t.Error("another model of the same agent stopped the server")
	}
	change(t, h, s.ID, neon)
	eventually(t, "the server stopped", func() bool { return !answers() })
}

func TestAnAgentThatNeverAnswersHoldsUpNoOtherThread(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startClaude(t, h, "one", "supervised")
	other := startClaude(t, h, "one", "supervised")
	h.AgyAs(t, map[string]string{"FAKE_AGY_SILENT": "1"})
	done := changing(t, h, s.ID)
	began := time.Now()
	change(t, h, other.ID, "opus")
	if err := h.SetAccess(other.ID, "full"); err != nil {
		t.Error(err)
	}
	sleep(t, h, other.ID)
	h.Threads().Refresh()
	if err := h.DeleteThread(other.ID, false); err != nil {
		t.Error(err)
	}
	if took := time.Since(began); took > 15*time.Second {
		t.Errorf("the other thread took %v", took)
	}
	select {
	case err := <-done:
		t.Fatalf("the change ended early: %v", err)
	default:
	}
	if err := <-done; err == nil || err.Error() != "Antigravity did not start, so this thread stays on Claude: Antigravity did not start its session in time" {
		t.Errorf("SetModel = %v", err)
	}
	wantAgent(t, h, s.ID, "claude", "haiku")
	tell(t, h, s.ID, "two")
	noHistory(t, lastLine(t, h, s.ID))
}
