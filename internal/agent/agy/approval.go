package agy

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/prompts"
	"github.com/nednella/orchestrator/internal/thread"
)

// ask is a request of agy's that waits on the owner: to run a tool, or with form to answer questions.
type ask struct {
	// id is the approval's. agy counts its requests from 1 in every process, so the id holds the call's too.
	id      string
	request json.RawMessage
	call    *call
	options options
	form    *form
}

func newAsk(request json.RawMessage, call *call) *ask {
	return &ask{id: strings.Trim(string(request), `"`) + "-" + call.id, request: request, call: call}
}

// options are the ids of the answers to an approval, "" for one agy does not offer. An answer that would also allow or
// refuse later calls is none of them.
type options struct{ allow, deny string }

type verdict int

const (
	askOwner verdict = iota
	allowed
	refused
)

func (c *connection) permission(id, params json.RawMessage) {
	var p struct {
		Call    toolCall `json:"toolCall"`
		Options []struct {
			ID   string `json:"optionId"`
			Kind string `json:"kind"`
		} `json:"options"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		c.logf("agy sent an approval that cannot be read: %v", err)
		c.rpc.Reply(id, cancelledOutcome)
		return
	}
	call := c.seen(p.Call)
	if c.interrupted || call == nil {
		c.rpc.Reply(id, cancelledOutcome)
		return
	}
	c.worked = true
	c.show(call)
	a := newAsk(id, call)
	for _, o := range p.Options {
		switch o.Kind {
		case "allow_once":
			a.options.allow = o.ID
		case "reject_once":
			a.options.deny = o.ID
		}
	}
	switch c.judge(call, p.Call, a.options) {
	case allowed:
		c.allow(a)
		c.rest(false)
	case refused:
		reason := ""
		if c.refusals < maxRefusals {
			c.refusals++
			reason = prompts.ReadRefused()
		}
		c.refuse(a, reason)
	default:
		c.asks = append(c.asks, a)
		c.stopTimer()
		c.host.Event(chat.Event{Kind: chat.KindApproval, ID: a.id, Parent: call.id, Tool: call.tool, Input: call.input, Agent: call.agent})
	}
}

// knownKinds are the kinds of tool call the connection may answer for. Any other is the owner's to answer.
var knownKinds = []string{"read", "edit", "delete", "move", "search", "execute", "think", "fetch", "other"}

// judge says who answers an ask. agy enforces no access itself: its plan mode is only an instruction to the model.
func (c *connection) judge(call *call, t toolCall, o options) verdict {
	switch {
	case o.allow == "" || !slices.Contains(knownKinds, t.Kind):
		return askOwner
	case c.access == thread.Full:
		return allowed
	case call.name == commandTool && c.runsUnasked(call.given.text("CommandLine")):
		return allowed
	case c.access != thread.Supervised && edits(call, t):
		if c.editsOwnFiles(call, t) {
			return allowed
		}
		return refused
	}
	return askOwner
}

// runsUnasked reports whether line is one of the commands every thread may run.
func (c *connection) runsUnasked(line string) bool {
	return c.start.Launch.Browser && runs(line, agent.BrowserCommand) ||
		slices.ContainsFunc(agent.ThreadCommands, func(command string) bool { return runs(line, command) })
}

func edits(call *call, t toolCall) bool {
	return call.name == editTool || call.name == writeTool || t.Kind == "edit" || t.Kind == "delete" || t.Kind == "move"
}

func (c *connection) editsOwnFiles(call *call, t toolCall) bool {
	for _, l := range t.Locations {
		if !c.isOwnFile(l.Path) {
			return false
		}
	}
	return c.isOwnFile(call.given.text("Path"))
}

var cancelledOutcome = map[string]any{"outcome": map[string]string{"outcome": "cancelled"}}

func (c *connection) allow(a *ask) { c.choose(a, a.options.allow) }

// refuse denies a call, which ends the turn of the agent that made it: the thread's goes on after a subagent's.
func (c *connection) refuse(a *ask, reason string) {
	c.choose(a, a.options.deny)
	c.halted = c.halted || !a.call.bySubagent()
	c.denied(reason)
}

func (c *connection) choose(a *ask, option string) {
	if option == "" {
		c.logf("agy does not offer that answer to %s, so the call is cancelled", a.call.name)
		c.rpc.Reply(a.request, cancelledOutcome)
		return
	}
	c.rpc.Reply(a.request, map[string]any{"outcome": map[string]string{"outcome": "selected", "optionId": option}})
}
