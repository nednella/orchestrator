package agy

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/folder"
)

// toolCall is what an update or an approval says of a tool call. An update may leave out what an earlier one said.
type toolCall struct {
	ID     string          `json:"toolCallId"`
	Name   string          `json:"name"`
	Kind   string          `json:"kind"`
	Status string          `json:"status"`
	Input  json.RawMessage `json:"rawInput"`
	Output json.RawMessage `json:"rawOutput"`
	// Content is a list for a tool call, and one block for a piece of text.
	Content   json.RawMessage `json:"content"`
	Locations []struct {
		Path string `json:"path"`
	} `json:"locations"`
}

// call is a tool call with no result yet: agy's name and input for it, and the tool and input the chat shows.
type call struct {
	id    string
	name  string
	given input
	tool  string
	input json.RawMessage
	// agent is the Agent call of the subagent that made it, "" for the thread's own agent.
	agent string
	shown bool
	// background is set once the turn that made the call is over, and task when the call goes on after it.
	background, task bool
}

// daemon reports whether the call starts a process that agy leaves running and does not wait on.
func (call *call) daemon() bool { return string(call.given["IsDaemon"]) == "true" }

func (call *call) bySubagent() bool { return strings.Contains(call.id, ":") }

// progress follows a tool call to its end.
func (c *connection) progress(t toolCall) {
	call := c.seen(t)
	if call == nil {
		return
	}
	if call.name != questionTool && !c.isPlan(call) {
		c.show(call)
	}
	if t.Status == "completed" || t.Status == "failed" {
		c.finish(call, t)
	}
}

// seen is the open call that t tells of, nil when it has ended: agy may tell of an end twice. Its name and input are the
// latest agy gave, since an approval is for those of its own request.
func (c *connection) seen(t toolCall) *call {
	if c.finished[t.ID] {
		return nil
	}
	i := slices.IndexFunc(c.calls, func(call *call) bool { return call.id == t.ID })
	if i < 0 {
		c.closeText()
		i = len(c.calls)
		c.calls = append(c.calls, &call{id: t.ID, name: t.Name, agent: c.agentOf(t.ID)})
	} else if t.Input == nil {
		return c.calls[i]
	}
	call := c.calls[i]
	call.name, call.given = cmp.Or(t.Name, call.name), readInput(t.Input)
	call.tool, call.input = c.translate(call.name, call.given)
	return call
}

func (c *connection) show(call *call) {
	if call.shown {
		return
	}
	call.shown = true
	if call.name == subagentTool {
		c.addAgent(call)
	}
	c.emit(chat.Event{Kind: chat.KindToolUse, ID: call.id, Tool: call.tool, Input: call.input, Agent: call.agent})
}

func (c *connection) finish(call *call, t toolCall) {
	c.finished[call.id] = true
	i := slices.Index(c.calls, call)
	c.calls = slices.Delete(c.calls, i, i+1)
	c.withdraw(func(a *ask) bool { return a.call == call })
	if call.background && !call.shown {
		return
	}
	text, failed := resultOf(t)
	if !failed && c.isPlan(call) {
		c.emit(chat.Event{Kind: chat.KindMessage, ID: call.id, Text: strings.TrimSpace(call.given.text("Content")), Agent: call.agent})
		return
	}
	c.show(call)
	c.host.Event(chat.Event{Kind: chat.KindToolResult, Parent: call.id, Text: text, Error: failed, Agent: call.agent})
	if failed && call.name == subagentTool {
		c.agents = slices.DeleteFunc(c.agents, func(s *subagent) bool { return s.call == call.id })
	}
	if call.task {
		c.host.Event(chat.Event{Kind: chat.KindTaskEnd, ID: call.id, Parent: call.id, Error: failed})
		// The host opens a turn for agy's report of the end.
		c.openOwnTurn()
	}
}

// isPlan reports whether the call writes the plan agy asks the owner to approve, into its own folder for the session.
// The chat shows it as a reply: agy then ends its turn, and the owner's next message answers it.
func (c *connection) isPlan(call *call) bool {
	var artifact struct {
		RequestFeedback bool
	}
	_ = json.Unmarshal(call.given["ArtifactMetadata"], &artifact)
	return call.name == writeTool && artifact.RequestFeedback && c.isOwnFile(call.given.text("Path"))
}

// isOwnFile reports whether path is in the folder where agy keeps the session's plans and notes.
func (c *connection) isOwnFile(path string) bool {
	return filepath.IsAbs(path) && folder.Inside(path, filepath.Join(c.home, ".gemini", "antigravity-cli", "brain", c.session.id))
}

// leaveBehind ends the wait on the calls of a turn that is over. The ones that still run, as a daemon does, go on as
// tasks, unless agy killed them.
func (c *connection) leaveBehind(killed bool) {
	for _, call := range c.calls {
		if call.background {
			continue
		}
		call.background = true
		if killed || call.agent != "" || !call.shown {
			continue
		}
		call.task = true
		kind := call.tool
		if kind == "Bash" {
			kind = chat.TaskShell
		}
		c.host.Event(chat.Event{Kind: chat.KindTaskStart, ID: call.id, Parent: call.id, Tool: kind, Text: call.given.text("toolSummary")})
	}
}

// stopTasks tells the end of the tasks, which an interrupt kills.
func (c *connection) stopTasks() {
	for _, call := range c.calls {
		if call.task {
			call.task = false
			c.host.Event(chat.Event{Kind: chat.KindTaskEnd, ID: call.id, Parent: call.id, Error: true, Stop: chat.TaskStopped})
		}
	}
}

// subagent is what one Agent call started.
type subagent struct {
	call string
	// under is the Agent call the chat shows its work at: the outermost one, for a subagent of a subagent.
	under string
	// agent is the Agent call of the subagent that started it, "" for the thread's own agent.
	agent string
	// unseen is how many of its subagents have not shown yet.
	unseen int
}

func (c *connection) addAgent(call *call) {
	var several []json.RawMessage
	_ = json.Unmarshal(call.given["Subagents"], &several)
	under := call.agent
	if under == "" {
		under = call.id
	}
	c.agents = append(c.agents, &subagent{call: call.id, under: under, agent: call.agent, unseen: max(1, len(several))})
}

// agentOf is the Agent call whose subagent made the tool call id, "" for the thread's own. agy marks a subagent's call
// as <conversation>:<call> and does not say which Agent call started that conversation, so it is certain only when one
// alone may have. The calls of any other subagent count as the thread's own.
func (c *connection) agentOf(id string) string {
	child, _, ok := strings.Cut(id, ":")
	if !ok {
		return ""
	}
	if agent, ok := c.children[child]; ok {
		return agent
	}
	may := slices.DeleteFunc(slices.Clone(c.agents), func(s *subagent) bool { return s.unseen == 0 })
	if len(may) == 0 {
		may = c.agents
	}
	agent := ""
	if len(may) > 0 && !slices.ContainsFunc(may, func(s *subagent) bool { return s.under != may[0].under }) {
		agent = may[0].under
		may[0].unseen = max(0, may[0].unseen-1)
	}
	c.children[child] = agent
	return agent
}

// endAgents tells the end of the turn's subagents: agy tells of none, and keeps a prompt open while one works.
func (c *connection) endAgents(stopped bool) {
	for _, s := range slices.Backward(c.agents) {
		e := chat.Event{Kind: chat.KindTaskEnd, Parent: s.call, Agent: s.agent}
		if stopped {
			e.Error, e.Stop = true, chat.TaskStopped
		}
		c.host.Event(e)
	}
	c.agents = nil
}

// resultOf is the text of a call's result, and whether it failed, as a command that exits with a code other than 0 does.
func resultOf(t toolCall) (text string, failed bool) {
	var command struct {
		Output string `json:"output"`
		Exit   int    `json:"exit_code"`
	}
	if json.Unmarshal(t.Output, &command) != nil {
		_ = json.Unmarshal(t.Output, &command.Output)
	}
	var content []struct {
		Content struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	_ = json.Unmarshal(t.Content, &content)
	var texts []string
	for _, part := range content {
		if part.Content.Text != "" {
			texts = append(texts, part.Content.Text)
		}
	}
	text = strings.Join(texts, "\n")
	if text == "" {
		text = command.Output
	}
	return strings.ReplaceAll(text, "\r\n", "\n"), t.Status == "failed" || command.Exit != 0
}
