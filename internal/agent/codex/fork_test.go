package codex

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/codex/codextest"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/prompts"
	"github.com/nednella/orchestrator/internal/thread"
	"github.com/nednella/orchestrator/internal/usage"
)

// forkedThread is the conversation that a test with a script forks.
const forkedThread = "11111111-1111-7111-8111-111111111111"

func TestAForkGoesOnInACopyThatEndsWithTheTurnOfTheReply(t *testing.T) {
	t.Parallel()
	launch, server := withServer(t, agent.Launch{Resume: forkedThread, ForkAt: "turn-7/msg-1", Model: "codex/gpt-6-luna", Access: thread.Supervised, Prompt: "Be brief.", ForkNote: "You are a fork."})
	r := start(t, launch, script(replied(1, "one"), replied(2, "two")))
	if _, init := r.untilKind(chat.KindInit); init.ID != codextest.Thread {
		t.Errorf("init = %+v, want the fork, which can be resumed at once", init)
	}
	for _, text := range []string{"hi", "again"} {
		r.send(text)
		r.untilKind(chat.KindTurnEnd)
	}
	forks := r.wrote("thread/fork", "thread/start", "thread/resume")
	if len(forks) != 1 {
		t.Fatalf("codex opened %q, want one fork", forks)
	}
	got := paramsOf(t, forks[0])
	config, _ := got["config"].(map[string]any)
	servers, _ := config["mcp_servers"].(map[string]any)
	if servers[server] == nil || config["allow_login_shell"] != false {
		t.Errorf("the config = %v, want the one of every thread", config)
	}
	delete(got, "config")
	delete(got, "cwd")
	want := map[string]any{
		"threadId": forkedThread, "lastTurnId": "turn-7", "excludeTurns": true, "model": "gpt-6-luna", "developerInstructions": "Be brief.",
		"approvalPolicy": "on-request", "approvalsReviewer": "user", "sandbox": "read-only",
	}
	if object(got) != object(want) {
		t.Errorf("thread/fork has %s, want %s", object(got), object(want))
	}
	// The conversation keeps the prompt of the thread it forks, which has neither text.
	same(t, "what codex gets", r.messages(), []string{"start " + prompts.CodexSandbox() + " You are a fork. hi", "start again"})
}

func TestAForkThatCodexCannotMakeEndsTheRunWithItsReason(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ at, refusal, want string }{
		"a turn with no end":    {"turn-1/msg", "lastTurnId 'turn-1' identifies an in-progress turn", errUnfinished.Error()},
		"no such turn":          {"turn-1/msg", "turn not found: turn-1", errNotHeld.Error()},
		"no such conversation":  {"turn-1/msg", "no rollout found for thread id x", errGone.Error()},
		"no reply of codex's":   {"11111111-0000-4000-8000-000000000000", "", errNotHeld.Error()},
		"anything else it says": {"turn-1/msg", "the disk is full", "Codex refused: the disk is full"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{Resume: forkedThread, ForkAt: tt.at}, nil, env("FAKE_CODEX_GATED=1", "FAKE_CODEX_REFUSES=thread/fork "+object(map[string]any{"code": -32600, "message": tt.refusal})))
			r.open()
			if lines, exit := r.untilKind(chat.KindExit); exit.Text != tt.want || len(lines) != 1 {
				t.Errorf("the run ended with %q, want %q", lines, tt.want)
			}
		})
	}
}

// converse is a run of a fake codex that keeps its conversations in home and answers by itself.
func converse(t *testing.T, home string, launch agent.Launch) *run {
	t.Helper()
	r := start(t, launch, nil, env("FAKE_CODEX_SCRIPT=", "CODEX_HOME="+home))
	r.untilKind(chat.KindMode)
	return r
}

// ask sends the text as a turn of its own and returns its id and codex's reply.
func (r *run) ask(text string) (id string, reply chat.Event) {
	r.t.Helper()
	id = r.send(text)
	r.until(func(e chat.Event) bool {
		if e.Kind == chat.KindMessage {
			reply = e
		}
		return e.Kind == chat.KindTurnEnd
	})
	return id, reply
}

func (r *run) holds(want string) {
	r.t.Helper()
	if _, reply := r.ask("what was said"); reply.Text != want {
		r.t.Errorf("the conversation holds %q, want %q", reply.Text, want)
	}
}

// logged are the events of the kind that the chat log has.
func (r *run) logged(kind chat.Kind) []chat.Event {
	r.t.Helper()
	events, err := chat.ReadLog(r.log, 0, kind)
	if err != nil {
		r.t.Fatal(err)
	}
	return events
}

func TestAForkLeavesAThreadThatWorksAsItIs(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	r := converse(t, home, agent.Launch{})
	_, one := r.ask("one")
	_, two := r.ask("two")
	r.send("keep working")
	_, working := r.untilKind(chat.KindMessage)
	source := r.logged(chat.KindInit)[1].ID
	if source == "" {
		t.Fatal("the source names no conversation")
	}
	for at, want := range map[string]string{one.UUID: "one", two.UUID: "one, two"} {
		fork := converse(t, home, agent.Launch{Resume: source, ForkAt: at})
		fork.holds(want)
	}
	refused := start(t, agent.Launch{Resume: source, ForkAt: working.UUID}, nil, env("FAKE_CODEX_GATED=1", "FAKE_CODEX_SCRIPT=", "CODEX_HOME="+home))
	refused.open()
	if _, exit := refused.untilKind(chat.KindExit); exit.Text != errUnfinished.Error() {
		t.Errorf("a fork at the turn that runs ends with %q", exit.Text)
	}
	r.interrupt()
	r.untilKind(chat.KindTurnEnd)
	r.holds("one, two, keep working")
}

func TestAForkThatSleepsBeforeItsFirstMessageWakes(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	r := converse(t, home, agent.Launch{})
	_, one := r.ask("one")
	fork := converse(t, home, agent.Launch{Resume: r.logged(chat.KindInit)[1].ID, ForkAt: one.UUID})
	converse(t, home, agent.Launch{Resume: fork.logged(chat.KindInit)[0].ID}).holds("one")
}

// used are the tokens that the turn counts.
func (r *run) used(text string) (tokens usage.Tokens) {
	r.t.Helper()
	r.send(text)
	r.until(func(e chat.Event) bool {
		if e.Kind == chat.KindUsage {
			var call usage.Tokens
			if err := json.Unmarshal(e.Input, &call); err != nil {
				r.t.Fatal(err)
			}
			tokens.Add(call)
		}
		return e.Kind == chat.KindTurnEnd
	})
	return tokens
}

// counts is codex telling what the conversation used, in all and in the latest call.
func counts(turn, total, last int) string {
	return tells("thread/tokenUsage/updated", fmt.Sprintf(`{"turnId":"turn-%d","tokenUsage":{"total":{"inputTokens":%d},"last":{"inputTokens":%d}}}`, turn, total, last))
}

const noQuota = `{"message":"no quota","codexErrorInfo":"usageLimitExceeded"}`

// Codex does not say what a fork begins with, so the first count may be all of its source's.
func TestAForkDoesNotCountTheTokensOfItsSource(t *testing.T) {
	t.Parallel()
	next := script(begins(2), counts(2, 5700, 700), ends(2, "completed"))
	for name, tt := range map[string]struct {
		turn []string
		want int64
	}{
		"the plan refuses the first turn":  {script(counts(1, 5000, 900), fails(1, noQuota)), 0},
		"a gateway refuses the first turn": {script(counts(1, 5000, 900), fails(1, `{"message":"no budget","codexErrorInfo":"gatewaySpendLimitExceeded"}`)), 0},
		"the plan refuses the second call": {script(counts(1, 5000, 900), counts(1, 5000, 900), fails(1, noQuota)), 900},
		"one call":                         {script(counts(1, 5000, 900), ends(1, "completed")), 900},
		"two calls":                        {script(counts(1, 4900, 800), counts(1, 5000, 100), ends(1, "completed")), 900},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{Resume: forkedThread, ForkAt: "turn-7/msg-1"}, script(begins(1), tt.turn, next))
			for i, want := range []int64{tt.want, 700} {
				if got := r.used("hi"); got.Input != want {
					t.Errorf("turn %d counts %d, want %d", i+1, got.Input, want)
				}
			}
		})
	}
}
