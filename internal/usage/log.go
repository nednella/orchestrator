package usage

import (
	"bytes"
	"encoding/json"
	"slices"
	"time"

	"github.com/nednella/orchestrator/internal/chat"
)

// LogCursor reads the usage events of a thread's chat log a little at a time.
type LogCursor struct {
	after time.Time
	tail
}

// NewLogCursor counts only the events after the mark's time.
func NewLogCursor(m Mark) *LogCursor { return &LogCursor{after: m.After, tail: newTail(m.Offsets)} }

func (c *LogCursor) After() time.Time { return c.after }

func (c *LogCursor) Mark() Mark { return c.tail.mark(c.after) }

// Read counts what was written since the last read to the chat log at path, one part for each model, with those of the
// subagents apart. The log's init event tells the model the agent runs, so Read does not.
func (c *LogCursor) Read(path, _ string) (parts []Part, _ Current, err error) {
	latest := c.after
	err = c.lines(path, func(b []byte, known bool) {
		if !bytes.Contains(b, []byte(`"kind":"usage"`)) {
			return
		}
		var e chat.Event
		var t Tokens
		if json.Unmarshal(b, &e) != nil || e.Kind != chat.KindUsage || json.Unmarshal(e.Input, &t) != nil {
			return
		}
		at := time.UnixMilli(e.At)
		if !known && !at.After(c.after) {
			return
		}
		if at.After(latest) {
			latest = at
		}
		subagent := e.Agent != ""
		i := slices.IndexFunc(parts, func(p Part) bool { return p.Model == e.Model && p.Subagent == subagent })
		if i < 0 {
			i, parts = len(parts), append(parts, Part{Model: e.Model, Subagent: subagent})
		}
		parts[i].Add(t)
	})
	c.after = latest
	return parts, Current{}, err
}
