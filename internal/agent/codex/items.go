package codex

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/nednella/orchestrator/internal/chat"
)

// item is one step of a turn: a message, a piece of thinking or a tool call. Its fields depend on its type.
type item struct {
	Type     string `json:"type"`
	ID       string `json:"id"`
	ClientID string `json:"clientId"`
	Status   string `json:"status"`
	Text     string `json:"text"`

	Summary []string `json:"summary"`

	Command string `json:"command"`
	Process string `json:"processId"`
	Output  string `json:"aggregatedOutput"`
	Exit    *int   `json:"exitCode"`

	Changes []change `json:"changes"`

	Query  string     `json:"query"`
	Action *webAction `json:"action"`

	Path string `json:"path"`

	// Activity is what a subAgentActivity did to the subagent.
	Activity    string `json:"kind"`
	AgentThread string `json:"agentThreadId"`
	AgentPath   string `json:"agentPath"`
	Model       string `json:"model"`

	Server    string          `json:"server"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
	Result    *struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	} `json:"result"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`

	// raw is the whole item.
	raw json.RawMessage
}

// call is a tool call the chat shows, which has no result yet.
type call struct {
	use
	// by is the agent that made it.
	by *subagent
	// item is the id of the codex item it is of, and changes are all that item's.
	item    string
	changes []change
	// command and process are set for a command: what it runs, and codex's id of the process once codex tells it.
	command, process string
	// background is set once the turn that made the call is over, with the call's result told.
	background bool
	// lost is set for a command whose process codex does not know: codex tells no end of it.
	lost bool
}

const (
	whyStopped = "Stopped"
	// exitStopped is the exit code codex gives a command that it ended.
	exitStopped = -1
)

func readItem(params json.RawMessage) (i item, turn string) {
	var p struct {
		Item json.RawMessage `json:"item"`
		Turn string          `json:"turnId"`
	}
	_ = json.Unmarshal(params, &p)
	_ = json.Unmarshal(p.Item, &i)
	i.raw = p.Item
	return i, p.Turn
}

func (c *connection) itemStarted(by *subagent, params json.RawMessage) {
	i, turn := readItem(params)
	open := c.runs(by, turn)
	if i.Type == activityItem {
		c.activity(by, i, open)
		return
	}
	if !open {
		return
	}
	switch i.Type {
	case "userMessage":
		c.echoed(by, i)
	case "agentMessage", "reasoning", "plan", "contextCompaction":
	case "webSearch":
		// Codex says what it searches for only at the end of most searches.
		if i.Query != "" {
			c.show(by, i)
		}
	default:
		c.show(by, i)
	}
}

// echoed takes in a message that the client sent, which only the thread's own agent gets.
func (c *connection) echoed(by *subagent, i item) {
	if by == nil {
		c.joined(i.ClientID)
	}
}

func (c *connection) itemCompleted(by *subagent, params json.RawMessage) {
	i, turn := readItem(params)
	if i.Type == activityItem {
		return
	}
	open := c.callsOf(by, i.ID)
	if len(open) > 0 && open[0].background {
		c.taskEnded(open[0], i)
		return
	}
	// A command that a stop ended has its result already, and codex tells its end after the turn's.
	if !c.runs(by, turn) && len(open) == 0 {
		return
	}
	switch i.Type {
	case "userMessage":
		c.echoed(by, i)
	case "agentMessage", "plan":
		c.said(by, chat.KindMessage, turn, i.ID, i.Text)
	case "reasoning":
		c.said(by, chat.KindThought, turn, i.ID, strings.Join(i.Summary, "\n\n"))
	case "contextCompaction":
		// The chat of the thread loses nothing when a subagent's conversation gets shorter.
		if by == nil {
			c.host.Event(chat.Event{Kind: chat.KindCompact})
		}
	default:
		if len(open) == 0 {
			open = c.show(by, i)
		}
		text, failed := i.result()
		for _, call := range open {
			c.finish(call, text, failed)
		}
	}
}

func (c *connection) callsOf(by *subagent, item string) []*call {
	var calls []*call
	for _, call := range c.calls {
		if call.by == by && call.item == item {
			calls = append(calls, call)
		}
	}
	return calls
}

// show tells the host of the calls that i is, which the agent by makes.
func (c *connection) show(by *subagent, i item) []*call {
	var shown []*call
	for _, u := range c.uses(i) {
		call := &call{use: u, by: by, item: i.ID, changes: i.Changes}
		if i.Type == "commandExecution" {
			call.command, call.process = commandOf(i.Command), i.Process
		}
		shown = append(shown, call)
		c.tell(by, chat.Event{Kind: chat.KindToolUse, ID: u.id, Tool: u.tool, Input: u.input})
	}
	c.calls = append(c.calls, shown...)
	return shown
}

func (c *connection) forget(call *call) {
	if i := slices.Index(c.calls, call); i >= 0 {
		c.calls = slices.Delete(c.calls, i, i+1)
	}
}

func (c *connection) finish(call *call, text string, failed bool) {
	c.forget(call)
	c.host.Event(chat.Event{Kind: chat.KindToolResult, Parent: call.id, Text: text, Error: failed, Agent: call.by.agentCall()})
}

// leaveBehind ends the wait on the calls of a turn of the agent by that is over, and gives the commands that still run.
// Those go on in the background, where codex ends none by itself.
func (c *connection) leaveBehind(by *subagent, stopped bool) (running []string) {
	for _, call := range slices.Clone(c.calls) {
		switch {
		case call.background, call.by != by:
			continue
		case call.command == "" && stopped:
			c.finish(call, whyStopped, true)
			continue
		case call.command == "":
			c.finish(call, "The turn ended before this did", true)
			continue
		}
		running = append(running, "`"+call.command+"`")
		text := "Still runs in the background"
		if stopped {
			text = "Codex did not stop this command, which may still run"
		}
		// A shell with no end would keep a child thread awake for ever.
		if call.lost || stopped && call.process == "" {
			c.finish(call, text, stopped)
			continue
		}
		call.background = true
		c.host.Event(chat.Event{Kind: chat.KindToolResult, Parent: call.id, Text: text, Error: stopped, Agent: by.agentCall()})
		c.host.Event(chat.Event{Kind: chat.KindTaskStart, ID: call.id, Parent: call.id, Tool: chat.TaskShell, Text: call.command, Agent: by.agentCall()})
	}
	return running
}

// taskEnded tells the end of a command that outlived its turn. Its call has a result already, and a second one with no
// turn open would show the thread as working.
func (c *connection) taskEnded(call *call, i item) {
	c.forget(call)
	text, failed := i.result()
	c.host.Event(chat.Event{Kind: chat.KindTaskEnd, ID: call.id, Parent: call.id, Text: text, Error: failed})
}

// lose handles codex knowing no process of the call.
func (c *connection) lose(call *call) {
	call.lost = true
	if call.background && slices.Contains(c.calls, call) {
		c.forget(call)
		c.host.Event(chat.Event{Kind: chat.KindTaskEnd, ID: call.id, Parent: call.id, Text: "Codex no longer knows this command", Error: true})
	}
}

// result is the text of the item's result, and whether it failed.
func (i item) result() (text string, failed bool) {
	failed = i.Status == "failed" || i.Status == "declined"
	switch i.Type {
	case "commandExecution":
		text = i.Output
		if i.Exit != nil && *i.Exit != 0 {
			failed = true
			why := fmt.Sprintf("Exit code %d", *i.Exit)
			if *i.Exit == exitStopped {
				why = whyStopped
			}
			text = strings.TrimSuffix(why+"\n"+text, "\n")
		}
	case "mcpToolCall":
		if i.Result != nil {
			var texts []string
			for _, part := range i.Result.Content {
				if part.Text != "" {
					texts = append(texts, part.Text)
				}
			}
			text = strings.Join(texts, "\n")
		}
	}
	if i.Error != nil {
		text, failed = cmp.Or(text, i.Error.Message), true
	}
	if text == "" && failed {
		text = "Failed"
		if i.Status == "declined" {
			text = "Declined"
		}
	}
	return text, failed
}

// planned shows codex's list of steps, which it sends whole at each change.
func (c *connection) planned(by *subagent, params json.RawMessage) {
	var p struct {
		Turn string `json:"turnId"`
		Plan []struct {
			Step   string `json:"step"`
			Status string `json:"status"`
		} `json:"plan"`
	}
	if json.Unmarshal(params, &p) != nil || !c.runs(by, p.Turn) {
		return
	}
	type todo struct {
		Content    string `json:"content"`
		Status     string `json:"status"`
		ActiveForm string `json:"activeForm"`
	}
	todos := []todo{}
	for _, step := range p.Plan {
		status := step.Status
		if status == "inProgress" {
			status = "in_progress"
		}
		todos = append(todos, todo{step.Step, status, step.Step})
	}
	c.plans++
	id := fmt.Sprintf("%s/plan-%d", p.Turn, c.plans)
	c.tell(by, chat.Event{Kind: chat.KindToolUse, ID: id, Tool: "TodoWrite", Input: encode(map[string]any{"todos": todos})})
	c.tell(by, chat.Event{Kind: chat.KindToolResult, Parent: id})
}

// text is a reply, or the summary of codex's thinking, that codex still writes.
type text struct {
	by   *subagent
	kind chat.Kind
	id   string
	body strings.Builder
	// part is the number of the part of a summary that codex writes.
	part int
}

// wrote follows a text as codex writes it. The chat shows only that of the thread's own agent live.
func (c *connection) wrote(by *subagent, kind chat.Kind, params json.RawMessage) {
	var p struct {
		Turn  string `json:"turnId"`
		Item  string `json:"itemId"`
		Delta string `json:"delta"`
		Part  int    `json:"summaryIndex"`
	}
	if json.Unmarshal(params, &p) != nil || !c.runs(by, p.Turn) || p.Delta == "" {
		return
	}
	i := slices.IndexFunc(c.texts, func(t *text) bool { return t.id == p.Item })
	if i < 0 {
		i = len(c.texts)
		c.texts = append(c.texts, &text{by: by, kind: kind, id: p.Item, part: p.Part})
	}
	t, piece := c.texts[i], p.Delta
	if t.part != p.Part {
		t.part, piece = p.Part, "\n\n"+piece
	}
	t.body.WriteString(piece)
	if by != nil {
		return
	}
	live := chat.KindDelta
	if kind == chat.KindThought {
		live = chat.KindThinking
	}
	c.tell(by, chat.Event{Kind: live, ID: p.Item, Text: piece})
}

// said tells the whole text of a reply or of thinking that ended. The uuid of a reply names its turn, where codex forks.
func (c *connection) said(by *subagent, kind chat.Kind, turn, id, body string) {
	c.texts = slices.DeleteFunc(c.texts, func(t *text) bool { return t.id == id })
	if strings.TrimSpace(body) == "" {
		return
	}
	e := chat.Event{Kind: kind, ID: id, Text: body}
	switch {
	case kind != chat.KindMessage:
	case by == nil:
		e.UUID = replyUUID(turn, id)
	default:
		by.reply = body
	}
	c.tell(by, e)
}

// closeTexts keeps what codex wrote of the texts of the agent by that it did not end. They have no uuid, since codex does
// not hold them.
func (c *connection) closeTexts(by *subagent) {
	c.texts = slices.DeleteFunc(c.texts, func(t *text) bool {
		if t.by != by {
			return false
		}
		c.host.Event(chat.Event{Kind: t.kind, ID: t.id, Text: c.start.Hide(t.body.String()), Agent: by.agentCall()})
		return true
	})
}
