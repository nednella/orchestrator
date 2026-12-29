package codex

import (
	"testing"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/codex/codextest"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/host"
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
