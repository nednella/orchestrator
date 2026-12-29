// Package usage reads the tokens a thread's agent used from its transcripts, and prices them.
package usage

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Tokens is what API calls used, and what they cost at list prices.
type Tokens struct {
	Input      int64 `json:"input,omitempty"`
	Output     int64 `json:"output,omitempty"` // thinking included
	CacheRead  int64 `json:"cacheRead,omitempty"`
	CacheWrite int64 `json:"cacheWrite,omitempty"`
	Thinking   int64 `json:"thinking,omitempty"`
	Cost       int64 `json:"cost,omitempty"`     // millionths of a US dollar
	Unpriced   int64 `json:"unpriced,omitempty"` // how many of the tokens have no known price and so are not in Cost
}

// Total is every token the calls sent or got back.
func (t Tokens) Total() int64 { return t.Input + t.Output + t.CacheRead + t.CacheWrite }

// Dollars is the cost in US dollars.
func (t Tokens) Dollars() float64 { return float64(t.Cost) / 1e6 }

func (t *Tokens) Add(o Tokens) {
	t.Input += o.Input
	t.Output += o.Output
	t.CacheRead += o.CacheRead
	t.CacheWrite += o.CacheWrite
	t.Thinking += o.Thinking
	t.Cost += o.Cost
	t.Unpriced += o.Unpriced
}

// Sub is t without o.
func (t Tokens) Sub(o Tokens) Tokens {
	t.Add(Tokens{-o.Input, -o.Output, -o.CacheRead, -o.CacheWrite, -o.Thinking, -o.Cost, -o.Unpriced})
	return t
}

// Part is what one model used, in the thread itself or in its subagents.
type Part struct {
	Model    string
	Subagent bool
	Tokens
}

// Current is the model and effort the agent used last, "" while it has not run a turn yet.
type Current struct {
	Model  string
	Effort string
}

// Reader reads what a thread's agent used from its transcript, a little at a time, as its provider knows how.
type Reader interface {
	// Read counts what was written to the transcript at path since the last read, one part for each model, and
	// says what the agent used last. model is the one the agent reports it runs now, for a transcript whose lines
	// name none.
	Read(path, model string) ([]Part, Current, error)
	// After is the time of the latest message read.
	After() time.Time
	// Mark is where the reader stands, to start another reader from there.
	Mark() Mark
}

// Mark is where a reader stands in a thread's transcripts: the time of the latest message read, and how far each
// file was read. A reader started from a mark counts what one started after the same time counts, and only skips
// reading what lies before the offsets.
type Mark struct {
	After   time.Time        `json:"after"`
	Offsets map[string]int64 `json:"offsets,omitempty"`
}

// Cursor reads a thread's transcripts a little at a time. Claude Code writes each API response
// once per content block, so a message is counted once by its id.
type Cursor struct {
	start time.Time // no message up to this time is ever counted
	after time.Time // a file read for the first time is counted from this time on
	tail
	seen      map[string]bool
	current   Current
	currentAt time.Time
}

// NewCursor counts only the messages written after the mark's time: the ones before were counted
// by an earlier run of the app or belong to an earlier session of a resumed conversation.
func NewCursor(m Mark) *Cursor {
	return &Cursor{start: m.After, after: m.After, tail: newTail(m.Offsets), seen: map[string]bool{}}
}

// After is the time of the latest message read.
func (c *Cursor) After() time.Time { return c.after }

// Mark is where the cursor stands.
func (c *Cursor) Mark() Mark { return c.tail.mark(c.after) }

// Read counts what was written since the last read to the transcript at path and to the transcripts
// of its subagents, which Claude Code keeps in <session id>/subagents beside it. It returns one part
// for each model, the thread's own before its subagents'. The lines name their model, so the one given is not used;
// the newest line of the thread's own transcript says what it used last. With no path there is no transcript yet.
func (c *Cursor) Read(path, _ string) ([]Part, Current, error) {
	if path == "" {
		return nil, c.current, nil
	}
	sums := map[Part]*Tokens{}
	var order []Part
	latest := c.after
	add := func(file string, subagent bool) error {
		return c.lines(file, func(b []byte, known bool) {
			c.count(b, known, subagent, &latest, func(model string, t Tokens) {
				key := Part{Model: model, Subagent: subagent}
				if sums[key] == nil {
					sums[key] = &Tokens{}
					order = append(order, key)
				}
				sums[key].Add(t)
			})
		})
	}
	if err := add(path, false); err != nil {
		return nil, c.current, err
	}
	agents, _ := filepath.Glob(filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents", "agent-*.jsonl"))
	for _, f := range agents {
		if err := add(f, true); err != nil {
			return nil, c.current, err
		}
	}
	c.after = latest
	slices.SortStableFunc(order, func(a, b Part) int {
		switch {
		case a.Subagent == b.Subagent:
			return 0
		case a.Subagent:
			return 1
		}
		return -1
	})
	out := make([]Part, len(order))
	for i, key := range order {
		out[i] = Part{Model: key.Model, Subagent: key.Subagent, Tokens: *sums[key]}
	}
	return out, c.current, nil
}

// line is the part of a transcript line that tells what an API response used.
type line struct {
	Type      string    `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	Effort    string    `json:"effort"`
	Message   struct {
		ID    string    `json:"id"`
		Model string    `json:"model"`
		Usage *apiUsage `json:"usage"`
	} `json:"message"`
}

type apiUsage struct {
	InputTokens              int64 `json:"input_tokens"`
	OutputTokens             int64 `json:"output_tokens"`
	CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
	CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
	CacheCreation            struct {
		Ephemeral5m int64 `json:"ephemeral_5m_input_tokens"`
		Ephemeral1h int64 `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation"`
	OutputTokensDetails struct {
		ThinkingTokens int64 `json:"thinking_tokens"`
	} `json:"output_tokens_details"`
	Speed string `json:"speed"`
}

// tail reads a set of files a little at a time: each read gives the whole lines added since the last one.
type tail struct {
	offsets map[string]int64
	read    map[string]bool // the files read by this tail, not only started from an offset
}

// newTail starts each file at its offset in offsets, which it copies.
func newTail(offsets map[string]int64) tail {
	t := tail{offsets: map[string]int64{}, read: map[string]bool{}}
	maps.Copy(t.offsets, offsets)
	return t
}

func (t tail) mark(after time.Time) Mark { return Mark{After: after, Offsets: maps.Clone(t.offsets)} }

// lines gives each whole line added to file since the last read, and whether the file was read before. A file
// started from an offset was not: its lines are still counted by their time. A line still being written is left
// for the next read. A file that is not there yet has nothing to give.
func (t tail) lines(file string, each func(b []byte, known bool)) error {
	start := t.offsets[file]
	info, err := os.Stat(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Size() == start {
		return nil
	}
	f, err := os.Open(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	known := t.read[file]
	if info.Size() < start {
		start = 0 // the file was replaced
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return err
	}
	r := bufio.NewReaderSize(f, 1<<16)
	for {
		b, err := r.ReadBytes('\n')
		if err != nil {
			break
		}
		start += int64(len(b))
		each(b, known)
	}
	t.offsets[file] = start
	t.read[file] = true
	return nil
}

// count counts the line's message, once. In a file read before, every line after c.start is new; in a file read for the
// first time, only the lines after c.after are. The lines up to c.start can come after the first read too: Claude Code
// writes a fork's transcript with its source's messages first, under their own times, and a read may come before it has
// written them all. latest moves to the time of the latest line counted, and the thread's own newest line, not a
// subagent's, sets what the agent used last.
func (c *Cursor) count(b []byte, known, subagent bool, latest *time.Time, each func(model string, t Tokens)) {
	if !bytes.Contains(b, []byte(`"usage"`)) {
		return
	}
	var l line
	if json.Unmarshal(b, &l) != nil || l.Type != "assistant" || l.Message.Usage == nil || l.Message.ID == "" {
		return
	}
	// The event log keeps the time of the latest message in milliseconds.
	at := l.Timestamp.Truncate(time.Millisecond)
	if !at.After(c.start) || !known && !at.After(c.after) {
		return
	}
	if l.Timestamp.After(*latest) {
		*latest = l.Timestamp
	}
	if c.seen[l.Message.ID] {
		return
	}
	c.seen[l.Message.ID] = true
	u := *l.Message.Usage
	t := Tokens{
		Input: u.InputTokens, Output: u.OutputTokens, CacheRead: u.CacheReadInputTokens, CacheWrite: u.CacheCreationInputTokens,
		Thinking: u.OutputTokensDetails.ThinkingTokens,
	}
	var priced bool
	if t.Cost, priced = cost(l.Message.Model, u); !priced {
		t.Unpriced = t.Total()
	}
	if t.Total() == 0 {
		return
	}
	if !subagent && l.Timestamp.After(c.currentAt) {
		c.current, c.currentAt = Current{Model: l.Message.Model, Effort: l.Effort}, l.Timestamp
	}
	each(l.Message.Model, t)
}
