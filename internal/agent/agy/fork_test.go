package agy

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/host"
	"github.com/nednella/orchestrator/internal/prompts"
	"github.com/nednella/orchestrator/internal/thread"
	"github.com/nednella/orchestrator/internal/usage"
)

// forkedSession is the id of the fork that the recorded session fork-replay makes, which ends at step-6.
const forkedSession = "22222222-2222-4222-8222-222222222222"

func TestTheUUIDOfAMessageNamesItsStep(t *testing.T) {
	for id, want := range map[string]string{"step-0": "11111111-0000-4000-8000-000000000000", "step-26": "11111111-0000-4000-8000-00000000001a", "step-": "", "26": "", "step--1": ""} {
		got := messageUUID(fakeSession, id)
		if got != want {
			t.Errorf("messageUUID(%q) = %q, want %q", id, got, want)
		}
		if step := stepOf(got); got != "" && step != id {
			t.Errorf("stepOf(%q) = %q, want %q", got, step, id)
		}
	}
	for _, uuid := range []string{"", "x", "11111111-0000-4000-8000-"} {
		if step := stepOf(uuid); step != "" {
			t.Errorf("stepOf(%q) = %q", uuid, step)
		}
	}
}

// opened are the requests that open a session with method, each as "<session>|<step>|<system prompt>".
func (r *run) opened(method string) (all []string) {
	r.t.Helper()
	for _, line := range r.wrote(method) {
		var m struct{ Params sessionParams }
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			r.t.Fatal(err)
		}
		step, prompt := "", ""
		if fork := m.Params.Meta.JetBrains; fork != nil {
			step = fork.Air.Fork.Message
		}
		if p := m.Params.Meta.Antigravity.SystemPrompt; p != nil {
			prompt = p.Append
		}
		all = append(all, m.Params.ID+"|"+step+"|"+prompt)
	}
	return all
}

func TestAForkGoesOnInACopyThatEndsAtTheMessage(t *testing.T) {
	t.Parallel()
	launch := agent.Launch{Resume: fakeSession, ForkAt: messageUUID(fakeSession, "step-6"), Model: "agy/gemini-helium", Prompt: "Be brief. You are a fork.", ForkNote: "You are a fork."}
	r := start(t, launch, recorded(t, "fork-replay"))
	lines, init := r.untilKind(chat.KindInit)
	if init.ID != forkedSession || len(lines) != 0 {
		t.Errorf("init = %+v after %q, want the fork and none of its replay", init, lines)
	}
	r.untilKind(chat.KindMode)
	same(t, "forks", r.opened("session/fork"), []string{fakeSession + "|step-6|"})
	same(t, "loads", r.opened("session/load"), []string{forkedSession + "||You are a fork."})
	for _, method := range []string{"session/set_config_option", "session/set_mode"} {
		if got := r.wrote(method); len(got) != 1 || !strings.Contains(got[0], forkedSession) {
			t.Errorf("%s = %s, want one for the fork", method, got)
		}
	}
}

func TestAForkThatDoesNotEndAtTheMessageIsRefused(t *testing.T) {
	t.Parallel()
	answer := func(id int, rest string) string {
		return strings.Replace(answered(id, ""), `"result":{"stopReason":""}`, rest, 1)
	}
	forked := `{"dir":"out","msg":{"id":2,"method":"session/fork"}}`
	for _, tt := range []struct {
		name, step string
		steps      []string
		want       error
	}{
		{"an agy that copies all of it", "step-3", recorded(t, "fork-replay"), errNoFork},
		{"a copy without the message", "step-4", recorded(t, "fork-replay"), errNotHeld},
		{"a message in the middle of a turn", "step-1", script(forked, answer(2, `"result":{"sessionId":"`+forkedSession+`"}`),
			`{"dir":"out","msg":{"id":3,"method":"session/load"}}`,
			strings.Replace(said(1, "first"), `"params":{`, `"params":{"sessionId":"`+forkedSession+`",`, 1),
			strings.Replace(said(2, " \n"), `"params":{`, `"params":{"sessionId":"`+forkedSession+`",`, 1),
			strings.Replace(said(3, "last"), `"params":{`, `"params":{"sessionId":"`+forkedSession+`",`, 1),
			answer(3, `"result":{"sessionId":"`+forkedSession+`"}`)), errInTurn},
		{"no copy", "step-1", script(forked, answer(2, `"result":{"sessionId":"`+fakeSession+`"}`)), errNoFork},
		{"no such step", "step-99", script(forked, answer(2, `"error":{"code":-32602,"message":"the session has no step 99 to fork at"}`)), errNotHeld},
		{"an agy with no forks", "step-1", script(forked, answer(2, `"error":{"code":-32601,"message":"Method not found"}`)), errNoFork},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{Resume: fakeSession, ForkAt: messageUUID(fakeSession, tt.step)}, tt.steps, env("FAKE_AGY_GATED=1"))
			r.open()
			lines, exit := r.untilKind(chat.KindExit)
			if exit.Text != tt.want.Error() || len(lines) != 1 {
				t.Errorf("the run ended with %q, want %q", lines, tt.want)
			}
		})
	}
}

func TestTheRestOfATextAMessageCameIntoHasNoUUID(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, script(prompted(4), said(3, "one"), prompted(5), answered(4, "end_turn"), said(3, " two"), said(5, "three"), replyEnded(), answered(5, "end_turn")))
	r.send("go")
	r.untilKind(chat.KindDelta)
	r.send("and this")
	var got []string
	r.until(func(e chat.Event) bool {
		if e.Kind == chat.KindMessage {
			got = append(got, e.Text+" "+stepOf(e.UUID))
		}
		return e.Kind == chat.KindTurnEnd
	})
	same(t, "messages", got, []string{"one step-3", " two ", "three step-5"})
}

// converse is a run of a fake agy that keeps its conversations and answers by itself.
func converse(t *testing.T, launch agent.Launch, vars ...string) *run {
	t.Helper()
	r := start(t, launch, nil, env(append(vars, "FAKE_AGY_SCRIPT=")...))
	r.untilKind(chat.KindMode)
	return r
}

// ask sends the text as a turn of its own and returns its id and agy's reply.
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

func (r *run) rewinds() []chat.Event {
	r.t.Helper()
	events, err := chat.ReadLog(r.log, 0, chat.KindRewind)
	if err != nil {
		r.t.Fatal(err)
	}
	return events
}

func TestAnEditGoesOnInAForkThatEndsBeforeTheMessage(t *testing.T) {
	t.Parallel()
	r := converse(t, agent.Launch{Effort: "low", ForkNote: "You are a fork."})
	r.ask("one")
	two, _ := r.ask("two")
	r.ask("three")
	if err := host.ApplyFlags(r.ctx(), r.socket, Provider{}.EffortSettings("medium")); err != nil {
		t.Fatal(err)
	}
	if text, err := host.Rewind(r.ctx(), r.socket, two, ""); err != nil || text != "two" {
		t.Fatalf("Rewind = %q, %v", text, err)
	}
	rewound := r.rewinds()
	if len(rewound) != 1 || rewound[0].ID != two || rewound[0].Conversation == "" {
		t.Fatalf("rewinds = %+v", rewound)
	}
	same(t, "loads", r.opened("session/load"), []string{rewound[0].Conversation + "||You are a fork."})
	options := r.wrote("session/set_config_option")
	if last := options[len(options)-1]; !strings.Contains(last, `"medium"`) || !strings.Contains(last, rewound[0].Conversation) {
		t.Errorf("the option set last = %s, want the effort the owner picked, for the fork", last)
	}
	r.send("four")
	if used := sum(r.turnUsed(nil)); used != (usage.Tokens{Input: 100, Output: 10, Unpriced: 110}) {
		t.Errorf("tokens after the edit = %+v, want those of the turn alone", used)
	}
	r.holds("one, four")
	// Rewind does not wait until agy has read the cancel; the reply to the message after it shows that agy has.
	if got := r.wrote("session/cancel"); len(got) != 1 {
		t.Errorf("cancels = %s, want one, of the conversation it left", got)
	}
}

func TestAnEditOfTheFirstMessageStartsAnEmptyConversation(t *testing.T) {
	t.Parallel()
	r := converse(t, agent.Launch{Prompt: "Be brief."})
	one, first := r.ask("one")
	r.ask("two")
	if text, err := host.Rewind(r.ctx(), r.socket, one, ""); err != nil || text != "one" {
		t.Fatalf("Rewind = %q, %v", text, err)
	}
	same(t, "new sessions", r.opened("session/new"), []string{"||Be brief.", "||Be brief."})
	r.holds("nothing")
	if _, again := r.ask("again"); again.UUID == first.UUID || stepOf(again.UUID) == "" {
		t.Errorf("uuid = %q after %q in the conversation before", again.UUID, first.UUID)
	}
}

func TestAnEditThatFailsLeavesTheConversationAsItWas(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, env, before, want string }{
		{"an agy that cannot fork at a message", "FAKE_AGY_VERSION=1.5.27", "one", errNoFork.Error()},
		{"a copy that does not open", `FAKE_AGY_REFUSES=session/load {"code":-32603,"message":"no space left"}`, "one", "no space left"},
		{"a message before it with no reply", "FAKE_AGY_VERSION=1.6.4", "say nothing", errUnanswered.Error()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := converse(t, agent.Launch{}, tt.env)
			r.ask(tt.before)
			two, _ := r.ask("two")
			r.ask("three")
			if _, err := host.Rewind(r.ctx(), r.socket, two, ""); err == nil || !strings.HasSuffix(err.Error(), tt.want) {
				t.Errorf("Rewind = %v, want %q", err, tt.want)
			}
			if got := r.rewinds(); len(got) != 0 {
				t.Errorf("rewinds = %+v", got)
			}
			if got := r.wrote("session/cancel"); got != nil {
				t.Errorf("cancels = %s", got)
			}
			r.holds(tt.before + ", two, three")
		})
	}
}

func TestAnEditEndsWhatRunsInTheBackground(t *testing.T) {
	t.Parallel()
	r := converse(t, agent.Launch{Access: thread.Full})
	r.ask("one")
	daemon := r.send("daemon-running")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	if !slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "task_start") }) {
		t.Fatalf("no task started:\n%s", strings.Join(lines, "\n"))
	}
	if _, err := host.Rewind(r.ctx(), r.socket, daemon, ""); err != nil {
		t.Fatal(err)
	}
	if _, end := r.untilKind(chat.KindTaskEnd); end.Stop != chat.TaskStopped {
		t.Errorf("the task ended with %+v", end)
	}
	r.holds("one")
}

func TestAnEditTellsTheAccessAgain(t *testing.T) {
	t.Parallel()
	r := converse(t, agent.Launch{Access: thread.Read})
	r.ask("one")
	if err := host.SetMode(r.ctx(), r.socket, chat.ModeOf(thread.Supervised)); err != nil {
		t.Fatal(err)
	}
	two, _ := r.ask("two")
	r.ask("three")
	if _, err := host.Rewind(r.ctx(), r.socket, two, ""); err != nil {
		t.Fatal(err)
	}
	r.ask("two again")
	r.ask("three again")
	told := prompts.AccessChange(prompts.Write(), "two")
	same(t, "prompts", r.prompts(), []string{"one", told, "three", told + " again", "three again"})
}
