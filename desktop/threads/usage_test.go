package threads_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nednella/orchestrator/desktop/threads"
	"github.com/nednella/orchestrator/internal/bus"
	"github.com/nednella/orchestrator/internal/thread"
	"github.com/nednella/orchestrator/internal/usage"
)

func assistantLine(id string, at time.Time, input, output int64) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"id":%q,"model":"claude-opus-5-5","usage":{"input_tokens":%d,"output_tokens":%d}}}`+"\n",
		at.UTC().Format(time.RFC3339Nano), id, input, output)
}

func appendLines(t *testing.T, path string, lines ...string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, l := range lines {
		if _, err := f.WriteString(l); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUsageIsCountedOncePerMessage(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	s, err := h.Threads().Create(h.Threads().Current(), "#4 work", "", 4, thread.Supervised)
	if err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(t.TempDir(), "conv.jsonl")
	stop := fmt.Sprintf(`{"transcript_path":%q}`, transcript)
	reply := time.Now().Add(100 * time.Millisecond) // a reply comes after the thread started
	appendLines(t, transcript,
		assistantLine("msg_old", time.Now().Add(-time.Hour), 999, 999), // an earlier session of a resumed conversation
		assistantLine("msg_1", reply, 1000, 100), assistantLine("msg_1", reply, 1000, 100))
	h.Observe(t, s.ID, "Stop", stop)

	eventually(t, "the turn's tokens on the row", func() bool {
		row, ok := h.Thread(s.ID)
		return ok && row.Tokens == 1100
	})
	appendLines(t, transcript, assistantLine("msg_2", time.Now().Add(time.Second), 10, 1))
	h.Observe(t, s.ID, "UserPromptSubmit", `{"prompt":"more"}`)
	h.Observe(t, s.ID, "Stop", stop)
	eventually(t, "the second turn's tokens", func() bool {
		row, _ := h.Thread(s.ID)
		return row.Tokens == 1111
	})
	row, _ := h.Thread(s.ID)
	if row.Cost != 0.00606 {
		t.Errorf("cost = %v, want 1010 input at $4 and 101 output at $20 per million", row.Cost)
	}

	second := h.Restart(t)
	eventually(t, "the total read back from the event log", func() bool {
		row, ok := second.Thread(s.ID)
		return ok && row.Tokens == 1111
	})
	second.Observe(t, s.ID, "UserPromptSubmit", `{"prompt":"again"}`)
	second.Observe(t, s.ID, "Stop", stop)
	time.Sleep(200 * time.Millisecond)
	led, err := second.Ledger(30, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(led.Work) != 1 || led.Work[0].Issue != 4 || led.Work[0].Tokens != 1111 || led.Usage.Totals.Threads != 1 {
		t.Errorf("work = %+v, usage = %+v: a message was counted twice or lost", led.Work, led.Usage)
	}
}

func TestForkCountsOnlyItsOwnUsage(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	src := talkedThread(t, h)
	copied := []string{assistantLine("msg_1", time.Now().Add(-time.Minute), 1000, 100), assistantLine("msg_2", time.Now(), 2000, 200)}
	fork, err := h.ForkThread(src.ID, "r1b")
	if err != nil {
		t.Fatal(err)
	}

	transcript := writtenTranscript(t)
	appendLines(t, transcript, `{"type":"queue-operation"}`+"\n")
	reads := h.Threads().UsageReads()
	h.Observe(t, fork.ID, "UserPromptSubmit", fmt.Sprintf(`{"prompt":"go","transcript_path":%q}`, transcript))
	eventually(t, "a read before Claude has copied the source's messages", func() bool { return h.Threads().UsageReads() > reads })
	time.Sleep(100 * time.Millisecond) // the read is counted as it begins
	appendLines(t, transcript, copied...)
	appendLines(t, transcript, assistantLine("msg_3", time.Now(), 10, 1))
	h.Observe(t, fork.ID, "Stop", "{}")
	eventually(t, "the fork's turn in the event log", func() bool { return len(h.Events(t, "usage")) > 0 })
	if row, _ := h.Thread(fork.ID); row.Tokens != 11 {
		t.Errorf("tokens = %d, want the 11 of the fork's own message", row.Tokens)
	}

	second := h.Restart(t)
	appendLines(t, transcript, assistantLine("msg_4", time.Now(), 100, 10))
	second.Observe(t, fork.ID, "UserPromptSubmit", `{"prompt":"more"}`)
	second.Observe(t, fork.ID, "Stop", "{}")
	eventually(t, "the fork's own tokens after a restart", func() bool {
		row, _ := second.Thread(fork.ID)
		return row.Tokens == 121
	})
}

func TestRowShowsTheModelAndEffortTheAgentUsedLast(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	s, err := h.Threads().Create(h.Threads().Current(), "#4 work", "", 4, thread.Supervised)
	if err != nil {
		t.Fatal(err)
	}
	if s.Model != "" || s.Effort != "" {
		t.Fatalf("row at start = %s %s, want no choice", s.Model, s.Effort)
	}
	transcript := filepath.Join(t.TempDir(), "conv.jsonl")
	stop := fmt.Sprintf(`{"transcript_path":%q}`, transcript)
	line := func(id, model, effort string, at time.Time) string {
		return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"effort":%q,"message":{"id":%q,"model":%q,"usage":{"input_tokens":1,"output_tokens":1}}}`+"\n",
			at.UTC().Format(time.RFC3339Nano), effort, id, model)
	}
	reply := time.Now().Add(100 * time.Millisecond)
	appendLines(t, transcript, line("msg_1", "claude-opus-5-5", "high", reply), line("msg_2", "claude-fable-5-1", "medium", reply.Add(time.Millisecond)))
	h.Observe(t, s.ID, "Stop", stop)
	eventually(t, "the row showing the newest line's model", func() bool {
		row, _ := h.Thread(s.ID)
		return row.Model == "claude-fable-5-1" && row.Effort == "medium"
	})
	eventually(t, "the state file keeping it", func() bool {
		rec, err := bus.ReadState(h.State, s.ID)
		return err == nil && rec.Model == "claude-fable-5-1" && rec.Effort == "medium"
	})

	second := h.Restart(t)
	eventually(t, "the row after a restart", func() bool {
		row, ok := second.Thread(s.ID)
		return ok && row.Model == "claude-fable-5-1" && row.Effort == "medium"
	})
	if events := second.Events(t, "usage"); len(events) != 2 || events[1].Model != "claude-fable-5-1" || events[1].Effort != "medium" {
		t.Errorf("usage events = %+v, want one per model, with the effort the turn ran on", events)
	}
}

func TestUsageIsCountedAtEachHookAndRecordedAtTheEndOfATurn(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	s, err := h.Threads().Create(h.Threads().Current(), "#4 work", "", 4, thread.Supervised)
	if err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(t.TempDir(), "conv.jsonl")
	h.Observe(t, s.ID, "UserPromptSubmit", fmt.Sprintf(`{"prompt":"go","transcript_path":%q}`, transcript))
	appendLines(t, transcript, assistantLine("msg_1", time.Now().Add(100*time.Millisecond), 1000, 100))
	h.Observe(t, s.ID, "PostToolUse", `{"tool_name":"Bash"}`)
	eventually(t, "the tokens of a turn still running", func() bool {
		row, _ := h.Thread(s.ID)
		return row.Tokens == 1100
	})
	if led, err := h.Ledger(30, ""); err != nil || led.Usage.Totals.Tokens != 0 {
		t.Fatalf("usage = %+v, %v: the event log got usage before the turn ended", led.Usage.Totals, err)
	}

	h.Observe(t, s.ID, "Stop", "{}")
	// Claude Code writes a turn's last reply a few milliseconds after its Stop hook.
	appendLines(t, transcript, assistantLine("msg_2", time.Now().Add(time.Second), 10, 1))
	eventually(t, "the reply written after the Stop", func() bool {
		row, _ := h.Thread(s.ID)
		return row.Tokens == 1111
	})
	led, err := h.Ledger(30, "")
	if err != nil {
		t.Fatal(err)
	}
	if led.Usage.Totals.Tokens != 1111 || len(led.Work) != 1 || led.Work[0].Tokens != 1111 {
		t.Errorf("usage = %+v, work = %+v: the stats do not add up to the transcript", led.Usage.Totals, led.Work)
	}

	h.Observe(t, s.ID, "UserPromptSubmit", `{"prompt":"more"}`)
	appendLines(t, transcript, assistantLine("msg_3", time.Now().Add(2*time.Second), 100, 10))
	h.Observe(t, s.ID, "PostToolUse", `{"tool_name":"Bash"}`)
	second := h.Restart(t)
	eventually(t, "the recorded usage and the usage read again after a restart in a turn", func() bool {
		row, _ := second.Thread(s.ID)
		return row.Tokens == 1221
	})
}

func TestRecordedUsageSavesHowFarTheTranscriptWasRead(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	s, err := h.Threads().Create(h.Threads().Current(), "#4 work", "", 4, thread.Supervised)
	if err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(t.TempDir(), "conv.jsonl")
	appendLines(t, transcript, assistantLine("msg_1", time.Now().Add(100*time.Millisecond), 1000, 100))
	h.Observe(t, s.ID, "Stop", fmt.Sprintf(`{"transcript_path":%q}`, transcript))

	project, token, _ := strings.Cut(s.ID, "/")
	path := filepath.Join(h.State, "data", project, "usage", token+".json")
	info, err := os.Stat(transcript)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the mark saved after the turn was recorded", func() bool {
		data, err := os.ReadFile(path)
		if err != nil {
			return false
		}
		var m usage.Mark
		return json.Unmarshal(data, &m) == nil && m.Offsets[transcript] == info.Size()
	})

	if err := h.SettleThread(s.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.DeleteThread(s.ID, false); err != nil {
		t.Fatal(err)
	}
	if exists(path) {
		t.Error("the mark is still there after the thread was deleted")
	}
}

func TestThreadAsleepAtTheStartShowsItsCost(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	s, err := h.Threads().Create(h.Threads().Current(), "#4 work", "", 4, thread.Supervised)
	if err != nil {
		t.Fatal(err)
	}
	transcript := writtenTranscript(t)
	appendLines(t, transcript, assistantLine("msg_1", time.Now().Add(100*time.Millisecond), 1000, 100))
	h.Observe(t, s.ID, "Stop", fmt.Sprintf(`{"session_id":"abc","transcript_path":%q}`, transcript))
	eventually(t, "the turn's usage in the event log", func() bool { return len(h.Events(t, "usage")) == 1 })
	if err := h.SettleThread(s.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the thread asleep", func() bool { return stateOf(h, s.ID) == "settled" })
	h.App.Stop()

	second := h.Restart(t)
	eventually(t, "the asleep thread's tokens after a restart", func() bool {
		row, ok := second.Thread(s.ID)
		return ok && row.State == "settled" && row.Tokens == 1100
	})
	if events := second.Events(t, "usage"); len(events) != 1 {
		t.Errorf("usage events = %+v, want the one turn's, recorded once", events)
	}
}

func TestRowCountsItsDescendantsUsage(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	parent := talked(t, h)
	child := childOf(t, h, parent, "Helper", threads.WhereFolder)
	grandchild := childOf(t, h, child, "Checker", threads.WhereFolder)
	reply := time.Now().Add(100 * time.Millisecond)
	for _, used := range []struct {
		id            string
		input, output int64
	}{{parent.ID, 1000, 100}, {child.ID, 10, 1}, {grandchild.ID, 100, 10}} {
		transcript := writtenTranscript(t)
		appendLines(t, transcript, assistantLine("msg_"+used.id, reply, used.input, used.output))
		h.Observe(t, used.id, "UserPromptSubmit", fmt.Sprintf(`{"prompt":"go","transcript_path":%q}`, transcript))
	}

	want := map[string]int64{parent.ID: 1221, child.ID: 121, grandchild.ID: 110}
	eventually(t, "each row's tokens with its descendants'", func() bool {
		for id, tokens := range want {
			if row, _ := h.Thread(id); row.Tokens != tokens {
				return false
			}
		}
		return true
	})
	if row, _ := h.Thread(parent.ID); row.Cost != 0.00666 {
		t.Errorf("cost = %v, want 1110 input at $4 and 111 output at $20 per million", row.Cost)
	}
}
