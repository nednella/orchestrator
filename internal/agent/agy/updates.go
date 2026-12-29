package agy

import (
	"encoding/json"
	"strings"

	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/usage"
)

// update is a session/update: a piece of a reply, a tool call or its progress, or news of the session.
type update struct {
	Kind      string `json:"sessionUpdate"`
	MessageID string `json:"messageId"`
	Commands  []struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Input       struct {
			Hint string `json:"hint"`
		} `json:"input"`
	} `json:"availableCommands"`
	Meta struct {
		Antigravity struct {
			Used *turnUsage `json:"turnUsage"`
		} `json:"antigravity"`
	} `json:"_meta"`
	toolCall
}

func (c *connection) update(params json.RawMessage) {
	var p struct {
		Session string `json:"sessionId"`
		Update  update `json:"update"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		c.logf("agy sent an update that cannot be read: %v", err)
		return
	}
	u := p.Update
	switch {
	case u.Kind == "available_commands_update":
		c.tellCommands(u)
		return
	case c.replay != nil && p.Session == c.replay.session:
		c.replay.see(u)
		return
	case p.Session != c.session.id:
		return
	}
	switch u.Kind {
	case "agent_message_chunk":
		c.chunk(chat.KindMessage, u)
	case "agent_thought_chunk":
		c.chunk(chat.KindThought, u)
	case "tool_call", "tool_call_update":
		c.progress(u.toolCall)
	case "usage_update":
		if used := u.Meta.Antigravity.Used; used != nil {
			c.used(*used)
		}
		c.closeText()
		c.rest(true)
		return
	default:
		return
	}
	if c.overtaken == nil || !c.ofStopped(u) {
		c.worked = true
		if !c.interrupted {
			c.overtaken = nil
		}
	}
	c.rest(false)
	c.flush()
}

// ofStopped reports whether u is from the turn before a stop, though the message that the stop overtook has its turn: the
// end of a call, or the rest of a reply.
func (c *connection) ofStopped(u update) bool {
	return u.Kind == "tool_call_update" || u.MessageID != "" && u.MessageID == c.split
}

// turnUsage is what agy used so far for the oldest open prompt, after each of its model calls. agy tells nothing of what
// its subagents use, nor of a turn it starts itself.
type turnUsage struct {
	Input      int64 `json:"inputTokens"`
	Output     int64 `json:"outputTokens"` // thinking included
	CacheRead  int64 `json:"cachedReadTokens"`
	CacheWrite int64 `json:"cachedWriteTokens"`
	Thinking   int64 `json:"thoughtTokens"`
}

// used tells of the tokens agy used since it last said. The plan pays for them, so they have no price.
func (c *connection) used(u turnUsage) {
	total := usage.Tokens{Input: u.Input, Output: u.Output, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite, Thinking: u.Thinking}
	total.Unpriced = total.Total()
	call := total.Sub(c.spent)
	if call.Total() <= 0 {
		return
	}
	c.spent = total
	c.host.Event(chat.Event{Kind: chat.KindUsage, Model: modelPrefix + c.session.model, Input: encode(call)})
}

// text is a block of a reply or of thinking that agy still writes. It is shown once it holds more than white space.
type text struct {
	kind  chat.Kind
	id    string
	body  strings.Builder
	shown bool
}

// piece is the text of an update that brings some.
func (u update) piece() string {
	var content struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(u.Content, &content)
	return content.Text
}

func (c *connection) chunk(kind chat.Kind, u update) {
	if c.text == nil || c.text.kind != kind || c.text.id != u.MessageID {
		c.closeText()
		c.text = &text{kind: kind, id: u.MessageID}
	}
	c.wrote = u.MessageID
	t, piece := c.text, u.piece()
	t.body.WriteString(piece)
	if !t.shown {
		piece = strings.TrimLeft(t.body.String(), "\n")
		if strings.TrimSpace(piece) == "" {
			return
		}
		t.shown = true
	}
	live := chat.KindDelta
	if kind == chat.KindThought {
		live = chat.KindThinking
	}
	c.emit(chat.Event{Kind: live, ID: t.id, Text: piece})
}

// closeText ends the block agy wrote last, since agy does not say where one ends.
func (c *connection) closeText() {
	t := c.text
	c.text = nil
	if t == nil || !t.shown {
		return
	}
	e := chat.Event{Kind: t.kind, ID: t.id, Text: c.start.Hide(strings.Trim(t.body.String(), "\n"))}
	if t.kind == chat.KindMessage && t.id != c.split {
		e.UUID = messageUUID(c.session.id, t.id)
	}
	c.emit(e)
}

// tellCommands tells of agy's slash commands, which it lists again unchanged.
func (c *connection) tellCommands(u update) {
	type command struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Hint        string `json:"argumentHint"`
	}
	commands := []command{}
	for _, a := range u.Commands {
		commands = append(commands, command{a.Name, a.Description, a.Input.Hint})
	}
	list := encode(commands)
	if string(list) == c.commands {
		return
	}
	c.commands = string(list)
	c.host.Event(chat.Event{Kind: chat.KindCommands, Input: list})
}
