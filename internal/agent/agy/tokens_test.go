package agy

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/host"
	"github.com/nednella/orchestrator/internal/thread"
	"github.com/nednella/orchestrator/internal/usage"
)

// answeredTokens is what agy's answers to the prompts of a recorded session say it used, all together.
func answeredTokens(t *testing.T, steps []string) (sum usage.Tokens) {
	t.Helper()
	for _, s := range steps {
		var line struct {
			Msg struct {
				Result struct {
					Usage turnUsage `json:"usage"`
				} `json:"result"`
			} `json:"msg"`
		}
		if err := json.Unmarshal([]byte(s), &line); err != nil {
			t.Fatal(err)
		}
		u := line.Msg.Result.Usage
		sum.Add(usage.Tokens{Input: u.Input, Output: u.Output, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite, Thinking: u.Thinking})
	}
	sum.Unpriced = sum.Total()
	return sum
}

// turnUsed plays the events up to the end of a turn, with act at each of its approvals, and returns the tokens of each
// model call the chat log has.
func (r *run) turnUsed(act func(ask chat.Event)) (calls []usage.Tokens) {
	r.t.Helper()
	r.until(func(e chat.Event) bool {
		switch e.Kind {
		case chat.KindApproval:
			act(e)
		case chat.KindUsage:
			var call usage.Tokens
			if err := json.Unmarshal(e.Input, &call); err != nil {
				r.t.Fatal(err)
			}
			if e.Model != "agy/gemini-4-neon" || e.Seq == 0 || call.Unpriced != call.Total() || call.Cost != 0 {
				r.t.Errorf("usage event = %+v, want one of the log with the model and no price", e)
			}
			calls = append(calls, call)
		}
		return e.Kind == chat.KindTurnEnd
	})
	return calls
}

func sum(calls []usage.Tokens) (total usage.Tokens) {
	for _, c := range calls {
		total.Add(c)
	}
	return total
}

func TestEachModelCallIsCountedOnce(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name         string
		calls, turns int
		act          func(r *run, ask chat.Event)
	}{
		{"command", 2, 1, nil},
		{"plan", 3, 1, nil},
		{"daemon", 2, 2, nil}, // agy tells nothing of the turn it starts itself
		{"subagent", 3, 1, nil},
		{"cancel", 1, 1, func(r *run, _ chat.Event) {
			if err := host.Interrupt(r.ctx(), r.socket); err != nil {
				r.t.Fatal(err)
			}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			steps := recorded(t, tt.name)
			r := start(t, agent.Launch{Access: thread.Supervised}, steps)
			r.send("go")
			var calls []usage.Tokens
			for range tt.turns {
				calls = append(calls, r.turnUsed(func(ask chat.Event) {
					if tt.act != nil {
						tt.act(r, ask)
						return
					}
					r.answer(ask.ID, true, "")
				})...)
			}
			if tt.name == "cancel" {
				r.send("again")
				calls = append(calls, r.turnUsed(nil)...)
				tt.calls++
			}
			if got, want := sum(calls), answeredTokens(t, steps); len(calls) != tt.calls || got != want {
				t.Errorf("%d calls used %+v, want %d and agy's own total, %+v", len(calls), got, tt.calls, want)
			}
		})
	}
}

// agy answers the first prompt when the second joins it, and counts from zero again for the second.
func TestASteeredTurnCountsBothPrompts(t *testing.T) {
	t.Parallel()
	steps := recorded(t, "steer")
	r := start(t, agent.Launch{Access: thread.Supervised}, steps)
	r.send("go")
	steered := false
	calls := r.turnUsed(func(ask chat.Event) {
		r.answer(ask.ID, true, "")
		if !steered {
			steered = true
			r.send("also")
		}
	})
	if got, want := sum(calls), answeredTokens(t, steps); len(calls) != 4 || got != want || want.Total() != 13111+40188 {
		t.Errorf("%d calls used %+v, want 4 and agy's own total, %+v", len(calls), got, want)
	}
}

func used(input int) string {
	return updated(fmt.Sprintf(`{"sessionUpdate":"usage_update","used":%d,"size":1048576,"_meta":{"antigravity":{"turnUsage":{"inputTokens":%[1]d}}}}`, input))
}

func inputs(calls []usage.Tokens) (all []int64) {
	for _, c := range calls {
		all = append(all, c.Input)
	}
	return all
}

func TestAnAnswerOutOfOrderCountsEachPromptOnce(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(prompted(4), gate, said(1, "Working"), used(100), prompted(5), answered(4, "end_turn"),
		prompted(6), used(300), answered(6, "end_turn"), used(70), used(90), answered(5, "end_turn")))
	for _, text := range []string{"go", "two", "three"} {
		r.send(text)
	}
	r.open()
	if got, want := inputs(r.turnUsed(nil)), []int64{100, 300, 70, 20}; !reflect.DeepEqual(got, want) {
		t.Errorf("counted %v, want %v", got, want)
	}
}

func TestAStopThatOvertakesAMessageCountsEachPromptOnce(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		steps []string
		want  []int64
	}{
		"run at once":              {script(used(150), answered(4, "cancelled"), used(80), answered(5, "end_turn")), []int64{100, 50, 80}},
		"cancelled":                {script(used(150), answered(4, "cancelled"), answered(5, "cancelled"), prompted(6), used(90), answered(6, "end_turn")), []int64{100, 50, 90}},
		"cancelled once it joined": {script(answered(4, "end_turn"), used(80), answered(5, "cancelled"), prompted(6), used(90), answered(6, "end_turn")), []int64{100, 80, 90}},
		"cancelled first":          {script(answered(5, "cancelled"), used(150), answered(4, "cancelled"), prompted(6), used(90), answered(6, "end_turn")), []int64{100, 50, 90}},
		"refused":                  {script(stopping(5), used(150), answered(4, "cancelled"), prompted(6), used(90), answered(6, "end_turn")), []int64{100, 50, 90}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{Access: thread.Supervised}, script(prompted(4), said(1, "Working"), used(100), prompted(5), cancelled(), tt.steps))
			r.send("go")
			r.untilKind(chat.KindDelta)
			r.send("two")
			r.untilWrote("session/prompt", 2)
			r.interrupt()
			calls := append(r.turnUsed(nil), r.turnUsed(nil)...)
			if got := inputs(calls); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("counted %v, want %v", got, tt.want)
			}
		})
	}
}

func TestWhatAgySaysAgainIsNotCounted(t *testing.T) {
	t.Parallel()
	// A resumed session says how full its context is, with nothing of a turn, before it takes a prompt.
	resumed := updated(`{"sessionUpdate":"usage_update","used":13740,"size":1048576}`)
	r := start(t, agent.Launch{Resume: fakeSession, Access: thread.Supervised}, script(resumed,
		prompted(4), used(100), used(100), used(250), answered(4, "end_turn"), used(250), updated(`{"sessionUpdate":"available_commands_update","availableCommands":[]}`), prompted(5), used(100), answered(5, "end_turn")))
	r.send("go")
	calls := r.turnUsed(nil)
	r.untilKind(chat.KindCommands) // agy's line after the one that says 250 again
	r.send("again")
	calls = append(calls, r.turnUsed(nil)...)
	if got, want := inputs(calls), []int64{100, 150, 100}; !reflect.DeepEqual(got, want) {
		t.Errorf("counted %v, want %v", got, want)
	}
	if strings.Contains(r.echo.String(), "usage") {
		t.Errorf("the pane shows the tokens:\n%s", r.echo)
	}
}
