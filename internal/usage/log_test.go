package usage

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/nednella/orchestrator/internal/chat"
)

// call is the chat log's line of a model call.
func call(t *testing.T, at time.Time, model string, input int64) string {
	t.Helper()
	return callOf(t, at, "", model, input)
}

// callOf is one of the subagent with the Agent call.
func callOf(t *testing.T, at time.Time, agent, model string, input int64) string {
	t.Helper()
	tokens, err := json.Marshal(Tokens{Input: input, Unpriced: input})
	if err != nil {
		t.Fatal(err)
	}
	line, err := json.Marshal(chat.Event{Seq: 1, At: at.UnixMilli(), Kind: chat.KindUsage, Agent: agent, Model: model, Input: tokens})
	if err != nil {
		t.Fatal(err)
	}
	return string(line) + "\n"
}

func TestALogIsCountedOnce(t *testing.T) {
	log := filepath.Join(t.TempDir(), "chat.jsonl")
	read := func(c *LogCursor, want ...Part) {
		t.Helper()
		parts, _, err := c.Read(log, "")
		if err != nil || len(parts) != len(want) || len(want) > 0 && !reflect.DeepEqual(parts, want) {
			t.Errorf("read %+v, %v; want %+v", parts, err, want)
		}
	}
	used := func(model string, input int64) Part {
		return Part{Model: model, Tokens: Tokens{Input: input, Unpriced: input}}
	}
	c := NewLogCursor(Mark{After: t0})
	read(c)
	appendTo(t, log,
		call(t, t0, "agy/a", 1000), // counted before
		`{"seq":2,"kind":"message","text":"\"kind\":\"usage\""}`+"\n",
		call(t, t0.Add(time.Second), "agy/a", 1), call(t, t0.Add(2*time.Second), "agy/b", 10), call(t, t0.Add(3*time.Second), "agy/a", 2))
	read(c, used("agy/a", 3), used("agy/b", 10))
	read(c)
	if !c.After().Equal(t0.Add(3 * time.Second)) {
		t.Errorf("after = %s", c.After())
	}

	// One started from the time alone, and one from the mark, count only what came later.
	later := []*LogCursor{NewLogCursor(Mark{After: c.After()}), NewLogCursor(c.Mark())}
	appendTo(t, log, call(t, t0.Add(4*time.Second), "agy/a", 5))
	for _, c := range append(later, c) {
		read(c, used("agy/a", 5))
	}
}

func TestTheSubagentsOfALogCountApart(t *testing.T) {
	log := filepath.Join(t.TempDir(), "chat.jsonl")
	appendTo(t, log, call(t, t0, "codex/a", 1), callOf(t, t0, "call-1", "codex/a", 10), callOf(t, t0, "call-2", "codex/a", 20), call(t, t0, "codex/a", 2))
	parts, _, err := NewLogCursor(Mark{}).Read(log, "")
	want := []Part{{Model: "codex/a", Tokens: Tokens{Input: 3, Unpriced: 3}}, {Model: "codex/a", Subagent: true, Tokens: Tokens{Input: 30, Unpriced: 30}}}
	if err != nil || !reflect.DeepEqual(parts, want) {
		t.Errorf("read %+v, %v; want %+v", parts, err, want)
	}
}

func TestALogIsReadFromWhereATranscriptWasLeft(t *testing.T) {
	dir := t.TempDir()
	transcript, log := filepath.Join(dir, "s.jsonl"), filepath.Join(dir, "chat.jsonl")
	appendTo(t, transcript, assistant("m1", "claude-opus-5-5", t0, 100, 0, 0, 0))
	first := NewCursor(Mark{})
	if _, _, err := first.Read(transcript, ""); err != nil {
		t.Fatal(err)
	}
	appendTo(t, log, call(t, t0.Add(-time.Second), "agy/a", 1000), call(t, t0.Add(time.Second), "agy/a", 7))
	second := NewLogCursor(first.Mark())
	if parts, _, err := second.Read(log, ""); err != nil || len(parts) != 1 || parts[0].Total() != 7 {
		t.Errorf("read %+v, %v; want only what came after the transcript's latest message", parts, err)
	}
	if m := second.Mark(); len(m.Offsets) != 2 {
		t.Errorf("mark = %+v, want how far both files were read", m)
	}
}
