package codex

import (
	"slices"
	"strings"
	"testing"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/codex/codextest"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/host"
	"github.com/nednella/orchestrator/internal/prompts"
	"github.com/nednella/orchestrator/internal/thread"
)

func (r *run) setMode(mode string) {
	r.t.Helper()
	if err := host.SetMode(r.ctx(), r.socket, mode); err != nil {
		r.t.Fatal(err)
	}
}

func planOnly(c *host.Config) { c.PlanOnly = true }

// sandboxes are the ones of the turns so far. Each turn must ask, and ask the owner.
func (r *run) sandboxes() []string {
	r.t.Helper()
	var all []string
	for _, line := range r.wrote("turn/start") {
		p := paramsOf(r.t, line)
		if p["approvalPolicy"] != "on-request" || p["approvalsReviewer"] != "user" {
			r.t.Errorf("a turn starts with %v", p)
		}
		all = append(all, object(p["sandboxPolicy"]))
	}
	return all
}

const (
	readOnly = `{"networkAccess":false,"type":"readOnly"}`
	noLimits = `{"type":"dangerFullAccess"}`
)

func TestEachTurnHasTheSandboxOfTheAccess(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		access thread.Access
		tune   func(*host.Config)
		want   string
	}{
		"Read":                             {thread.Read, env(), readOnly},
		"Supervised":                       {thread.Supervised, env(), readOnly},
		"Full":                             {thread.Full, env(), noLimits},
		"none":                             {"", env(), readOnly},
		"one it does not know":             {"root", env(), readOnly},
		"Full of a thread that only plans": {thread.Full, planOnly, readOnly},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{Access: tt.access}, replied(1, "OK"), tt.tune)
			r.send("go")
			r.untilKind(chat.KindTurnEnd)
			same(t, "the sandbox", r.sandboxes(), []string{tt.want})
			if start := paramsOf(t, r.wrote("thread/start")[0]); start["sandbox"] != "read-only" {
				t.Errorf("the thread starts with the sandbox %v", start["sandbox"])
			}
		})
	}
}

func TestAnAccessChangesBetweenTurns(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Read}, script(replied(1, "OK"), replied(2, "OK"), begins(3), gate, ends(3, "completed")))
	for _, mode := range []string{"", "default", "plan"} {
		if mode != "" {
			r.setMode(mode)
		}
		r.send("go")
		if mode != "plan" {
			r.untilKind(chat.KindTurnEnd)
		}
	}
	r.untilKind(chat.KindUser)
	if err := host.SetMode(r.ctx(), r.socket, "default"); err == nil {
		t.Error("the access changes while a turn runs")
	}
	r.open()
	r.untilKind(chat.KindTurnEnd)
	same(t, "the sandboxes", r.sandboxes(), []string{readOnly, readOnly, readOnly})
}

func TestTheModelKnowsTheSandboxOnceItIsIn(t *testing.T) {
	t.Parallel()
	questions, sandbox := prompts.CodexQuestions(), prompts.CodexSandbox()
	for name, tt := range map[string]struct {
		launch agent.Launch
		// modes are the accesses that the owner picks before the second and the third turn.
		modes  []string
		prompt string
		// told is the turn whose message has the text before it, 0 for none.
		told int
	}{
		"Read":      {agent.Launch{Access: thread.Read, Prompt: "Be brief."}, []string{"default", "plan"}, "Be brief.\n\n" + questions + "\n\n" + sandbox, 0},
		"no prompt": {agent.Launch{Access: thread.Supervised}, nil, questions + "\n\n" + sandbox, 0},
		"Full":      {agent.Launch{Access: thread.Full, Prompt: "Be brief."}, nil, "Be brief.\n\n" + questions, 0},
		// The conversation may have begun with Full access, and then has no such text.
		"after a sleep":         {agent.Launch{Access: thread.Supervised, Resume: codextest.Thread}, []string{"plan"}, questions + "\n\n" + sandbox, 1},
		"after a sleep in Full": {agent.Launch{Access: thread.Full, Resume: codextest.Thread}, nil, questions, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var steps []string
			for n := range len(tt.modes) + 1 {
				steps = append(steps, replied(n+1, "OK")...)
			}
			r := start(t, tt.launch, steps)
			for n := range len(tt.modes) + 1 {
				if n > 0 {
					r.setMode(tt.modes[n-1])
				}
				r.send("go")
				r.untilKind(chat.KindTurnEnd)
			}
			told := 1 + slices.IndexFunc(r.messages(), func(m string) bool { return strings.HasPrefix(m, "start "+sandbox+" ") })
			if times := strings.Count(strings.Join(r.messages(), ""), sandbox); told != tt.told || times != min(tt.told, 1) {
				t.Errorf("turn %d of %d has the text, want turn %d, once", told, times, tt.told)
			}
			opened := r.wrote("thread/start", "thread/resume")[0]
			if prompt := paramsOf(t, opened)["developerInstructions"]; prompt != tt.prompt {
				t.Errorf("the prompt is %v, want %v", prompt, tt.prompt)
			}
		})
	}
}

// The turn that codex refused never reached the model.
func TestTheSandboxIsToldAgainAfterARefusal(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised, Resume: codextest.Thread}, script(asks(1, "turn/start", `{}`), refuses(1, "busy"), replied(2, "OK"), replied(3, "OK")))
	for _, text := range []string{"one", "two", "three"} {
		r.send(text)
		r.untilKind(chat.KindTurnEnd)
	}
	sandbox := prompts.CodexSandbox()
	same(t, "what codex gets", r.messages(), []string{"start " + sandbox + " one", "start " + sandbox + " two", "start three"})
}

// Codex ends with the run that had Full access, and with it what it started there: a turn of its own, whose sandbox is
// the one of the turn before, and the commands that still run.
func TestAChangeFromFullStartsCodexAgain(t *testing.T) {
	t.Parallel()
	if !(Provider{}).Capabilities().FullNeedsRestart {
		t.Error("the app changes to and from Full with codex running")
	}
	own := script(tells("turn/started", `{"turn":{"id":"own"}}`), logs("began"))
	full := start(t, agent.Launch{Access: thread.Full}, script(replied(1, "OK"), own))
	full.send("go")
	full.untilKind(chat.KindTurnEnd)
	full.untilLogged("began")
	for _, mode := range []string{"plan", "default"} {
		if err := host.SetMode(full.ctx(), full.socket, mode); err == nil {
			t.Errorf("the run with Full changes to %q", mode)
		}
	}
	same(t, "the sandboxes in Full", full.sandboxes(), []string{noLimits})

	for access, mode := range map[thread.Access]string{thread.Read: "plan", thread.Supervised: "default"} {
		t.Run(string(access), func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{Access: access, Resume: codextest.Thread}, script(tells("turn/started", `{"turn":{"id":"turn-0"}}`), ends(0, "completed"),
				begins(1), asksToRun(0, "c", "/bin/zsh -c 'touch /etc/x'"), gets(0, no), ends(1, "completed")))
			r.send("go")
			_, asked := r.untilKind(chat.KindApproval)
			r.answer(asked.ID, false, "")
			r.untilKind(chat.KindTurnEnd)
			if err := host.SetMode(r.ctx(), r.socket, "bypassPermissions"); err == nil {
				t.Error("the run changes to Full")
			}
			r.setMode(mode)
			if opened := paramsOf(t, r.wrote("thread/resume")[0]); opened["sandbox"] != "read-only" {
				t.Errorf("the thread goes on with the sandbox %v", opened["sandbox"])
			}
			same(t, "the sandboxes", r.sandboxes(), []string{readOnly})
		})
	}
}
