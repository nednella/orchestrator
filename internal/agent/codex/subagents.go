package codex

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/nednella/orchestrator/internal/agent/rpc"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/thread"
)

const (
	// rootPath is codex's name of the thread's own agent, which the names of its subagents start with.
	rootPath = "/root"
	// maxSubagents is how many subagents of a thread codex runs at once, those of its subagents among them.
	maxSubagents = 3
)

// The kinds of a subAgentActivity, which tells what an agent did to a subagent.
const (
	activityItem = "subAgentActivity"
	wasStarted   = "started"
	wasStopped   = "interrupted"
	// hasCompleted comes only for a subagent that ended well. The end of its turn says each end.
	hasCompleted = "completed"
)

// subagent is an agent that codex runs in a thread of its own for another one of the conversation. In this package nil
// stands for the thread's own agent.
type subagent struct {
	thread string
	// path is codex's name of it, as /root/tests, and model the one it runs on, "" when codex did not tell.
	path, model string
	// by is the agent that started it, or that woke it first in this run.
	by *subagent
	// call is the Agent call that the chat shows its work under.
	call string
	// works is set while its task is open, and runs while codex runs its turn, the latest of which is turn.
	works, runs bool
	turn        string
	// reply is what it said last in the turn.
	reply string
	tally
	// telling is the reason of a denial that codex has not answered that it has.
	telling string
}

// agentCall is the Agent of the events of what a did.
func (a *subagent) agentCall() string {
	if a == nil {
		return ""
	}
	return a.call
}

func (a *subagent) name() string { return strings.TrimPrefix(a.path, rootPath+"/") }

func (c *connection) subagentOf(thread string) *subagent {
	if i := slices.IndexFunc(c.subagents, func(a *subagent) bool { return a.thread == thread }); i >= 0 {
		return c.subagents[i]
	}
	return nil
}

// tell gives the host an event of what the agent by did.
func (c *connection) tell(by *subagent, e chat.Event) {
	if by == nil {
		c.turn.shown = true
	}
	e.Agent = by.agentCall()
	c.host.Event(e)
}

// runs reports whether the turn is the open one of the agent by.
func (c *connection) runs(by *subagent, turn string) bool {
	if by == nil {
		return c.isOpen(turn)
	}
	return by.runs && by.turn == turn
}

// activity follows what the agent by did to a subagent. shows is set while by's turn is open: a call after that would open
// a turn of the host's.
func (c *connection) activity(by *subagent, i item, shows bool) {
	if i.Activity == hasCompleted {
		return
	}
	var calls []*call
	if shows {
		calls = c.show(by, i)
	}
	shown := false
	a := c.subagentOf(i.AgentThread)
	// An interrupt starts no turn, so one that this run has not named yet stays so.
	if a == nil && i.AgentThread != c.thread && i.Activity != wasStopped {
		a = &subagent{thread: i.AgentThread, path: i.AgentPath, model: i.Model, by: by}
		c.subagents = append(c.subagents, a)
	}
	switch {
	case a == nil:
	case i.Activity == wasStarted:
		a.call = i.ID
		c.work(a)
	case a.call == "":
		// It is of an earlier run, whose chat has ended. Its turn may start after by's has ended, when no call can show.
		a.call = i.ID + "#agent"
		if shows {
			calls = append(calls, c.show(by, item{Type: activityItem, Activity: wasStarted, ID: a.call, AgentPath: a.path, Model: a.model})...)
			shown = true
		}
	case i.Activity == wasStopped && !a.runs:
		c.rest(a, chat.Event{Error: true, Stop: chat.TaskStopped})
	}
	// The result comes before what the subagent asks: the host takes the asks of an Agent call that ends for answered.
	for _, call := range calls {
		c.finish(call, "", false)
	}
	if a == nil {
		return
	}
	// Codex keeps some messages until the subagent's next turn, so its row shows no work before one starts.
	if shown {
		c.host.Event(chat.Event{Kind: chat.KindTaskEnd, ID: a.call, Parent: a.call})
	}
	held := c.strangers[a.thread]
	delete(c.strangers, a.thread)
	for _, r := range held {
		c.handle(r, a)
	}
}

// work opens the task of a, for which the thread counts as working.
func (c *connection) work(a *subagent) {
	if !a.works {
		a.works = true
		c.host.Event(chat.Event{Kind: chat.KindTaskStart, ID: a.call, Parent: a.call, Tool: chat.TaskAgent, Text: a.name(), Agent: a.by.agentCall()})
	}
}

// rest ends the task of a as end says.
func (c *connection) rest(a *subagent, end chat.Event) {
	if a.works {
		a.works = false
		end.Kind, end.ID, end.Parent = chat.KindTaskEnd, a.call, a.call
		c.host.Event(end)
	}
}

func (c *connection) subagentStarted(a *subagent, params json.RawMessage) {
	a.turn, a.runs, a.reply = readTurn(params).ID, true, ""
	c.work(a)
}

// subagentCompleted handles the end of a's turn, which is the end of its work until another agent wakes it. The commands
// it left running go on, as those of a turn of the thread's do.
func (c *connection) subagentCompleted(a *subagent, params json.RawMessage) {
	e := readTurn(params)
	a.runs = false
	c.withdraw(func(o *ask) bool { return o.by == a })
	c.closeTexts(a)
	c.leaveBehind(a, e.Status == "interrupted")
	c.endCount(&a.tally, e.Error)
	switch e.Status {
	case "completed":
		c.rest(a, chat.Event{Text: a.reply})
	case "interrupted":
		c.rest(a, chat.Event{Error: true, Stop: chat.TaskStopped})
	default:
		c.rest(a, chat.Event{Error: true, Text: cmp.Or(e.Error, &turnError{}).sentence()})
	}
}

// statusChanged handles codex taking a subagent out of its memory, as it does with an idle one to make room. That ends the
// commands the subagent left, whose end codex may not tell.
func (c *connection) statusChanged(by *subagent, params json.RawMessage) {
	var p struct {
		Status struct {
			Type string `json:"type"`
		} `json:"status"`
	}
	_ = json.Unmarshal(params, &p)
	if by != nil && p.Status.Type == "notLoaded" {
		c.dropCommands(by)
	}
}

// dropCommands tells the end of the commands that the agent by left running and that codex ended with its thread.
func (c *connection) dropCommands(by *subagent) {
	for _, call := range slices.Clone(c.calls) {
		if call.by == by && call.background {
			c.forget(call)
			c.host.Event(chat.Event{Kind: chat.KindTaskEnd, ID: call.id, Parent: call.id, Error: true, Stop: chat.TaskStopped})
		}
	}
}

// hold keeps what codex tells or asks of a thread that no item has named, since codex tells of each thread apart: the item
// may come next. A thread that stays unnamed is no subagent the chat knows. Its asks are refused and its turn is ended,
// since nobody could see it work or stop it: codex names none that a stop caught as it started.
func (c *connection) hold(thread string, r rpc.Request) {
	held, waits := c.strangers[thread]
	c.strangers[thread] = append(held, r)
	if waits {
		return
	}
	c.rpc.After(c.limits.nameLimit, func() { c.stopStranger(thread) })
}

func (c *connection) stopStranger(id string) {
	held := c.strangers[id]
	delete(c.strangers, id)
	turn := ""
	for _, r := range held {
		switch {
		case r.ID != nil:
			c.asked(r, nil)
		case r.Method == "turn/started":
			turn = readTurn(r.Params).ID
		}
	}
	if turn == "" {
		return
	}
	// With no sandbox it needed no answer to do anything.
	if c.access == thread.Full {
		c.note("Codex ran a subagent that it did not name, so the chat does not show what it did. Orchestrator stops it and its commands")
	}
	const unlisted = "Codex did not say which commands run of a subagent that it did not name, so some may still run"
	if hasEnded(held, turn) {
		c.endCommands(id, unlisted)
		return
	}
	c.stopThread(id, turn, unlisted)
}

func hasEnded(told []rpc.Request, turn string) bool {
	return slices.ContainsFunc(told, func(r rpc.Request) bool { return r.Method == "turn/completed" && readTurn(r.Params).ID == turn })
}

// stopThread ends the turn of a thread that is not the connection's own, and then its commands with
// endCommands. Codex refuses while it has named the turn but not begun it, so a refusal is no answer.
func (c *connection) stopThread(thread, turn, unlisted string) {
	over := false
	stopped := func() {
		if !over {
			over = true
			c.endCommands(thread, unlisted)
		}
	}
	c.rpc.After(c.limits.stopLimit, func() {
		if !over {
			c.note("Codex did not stop a subagent, which may still work")
			stopped()
		}
	})
	var interrupt func()
	interrupt = func() {
		if over {
			return
		}
		c.call("turn/interrupt", map[string]string{"threadId": thread, "turnId": turn}, func(_ json.RawMessage, err error) {
			if err != nil && !hasEnded(c.strangers[thread], turn) {
				c.logf("codex did not stop a subagent: %v", err)
				c.rpc.After(200*time.Millisecond, interrupt)
				return
			}
			stopped()
		})
	}
	interrupt()
}

// endCommands ends the commands of a thread that is not the connection's own, and tells the owner of the ones that may
// still run: unlisted is the note for when codex does not say which run.
func (c *connection) endCommands(thread, unlisted string) {
	over, listed := false, false
	var left []running
	done := func() {
		if over {
			return
		}
		over = true
		if !listed {
			c.note(unlisted)
			return
		}
		var commands []string
		for _, command := range left {
			commands = append(commands, "`"+commandOf(command.Command)+"`")
		}
		c.note(mayStillRun(commands))
	}
	c.rpc.After(c.limits.stopLimit, done)
	c.running(thread, func(commands []running, err error) {
		listed = err == nil
		left = slices.Clone(commands)
		waits := len(commands)
		for _, command := range commands {
			c.end(thread, command.Process, func(terminated bool, _ error) {
				if terminated {
					left = slices.DeleteFunc(left, func(r running) bool { return r.Process == command.Process })
				}
				if waits--; waits == 0 {
					done()
				}
			})
		}
		if waits == 0 {
			done()
		}
	})
}

// denySubagent says no to the ask of a subagent. Codex takes no message of the client's for one, but mail as from another
// agent, which has to be there before the no: the subagent may end its turn right after it.
func (c *connection) denySubagent(a *ask, reason string) {
	refuse := func() { c.rpc.Reply(a.request, a.no) }
	if reason == "" || a.by.telling == reason {
		refuse()
		return
	}
	a.by.telling = reason
	mail := map[string]any{
		"type": "agent_message", "author": rootPath, "recipient": a.by.path,
		"content": []map[string]string{{"type": "input_text", "text": reason}},
	}
	c.call("thread/inject_items", map[string]any{"threadId": a.by.thread, "items": []any{mail}}, func(_ json.RawMessage, err error) {
		a.by.telling = ""
		if err != nil {
			c.logf("codex did not give a subagent the reason of a denial: %v", err)
		}
		refuse()
	})
}

// forgetSubagents ends the subagents and the commands they left, for an edit: codex itself ends only what the thread's own
// agent runs. Codex names no process of a command that needed an approval, so it is asked which run.
func (c *connection) forgetSubagents() {
	for _, a := range c.subagents {
		var known []string
		for _, call := range c.calls {
			if call.by == a && call.command != "" {
				known = append(known, "`"+call.command+"`")
			}
		}
		if a.runs {
			c.stopThread(a.thread, a.turn, mayStillRun(known))
		} else {
			c.endCommands(a.thread, mayStillRun(known))
		}
		c.dropCommands(a)
		c.endCount(&a.tally, nil)
		c.rest(a, chat.Event{Error: true, Stop: chat.TaskStopped})
	}
	c.subagents = nil
}
