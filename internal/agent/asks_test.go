package agent

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/nednella/orchestrator/internal/chat"
)

type testAsk string

func (a testAsk) ApprovalID() string { return ApprovalID(json.RawMessage(a), "call_1") }

type cancels struct {
	Host
	told []string
}

func (c *cancels) Event(e chat.Event) { c.told = append(c.told, string(e.Kind)+" "+e.ID) }

func TestAsks(t *testing.T) {
	t.Parallel()
	asks := Asks[testAsk]{`"1"`, "2", "3"}
	if got, ok := asks.Take("1-call_1"); !ok || got != `"1"` {
		t.Errorf("Take = %q, %v", got, ok)
	}
	if got, ok := asks.Take("1-call_1"); ok {
		t.Errorf("an ask is taken twice: %q", got)
	}
	h := &cancels{}
	asks.Withdraw(h, func(a testAsk) bool { return a == "3" }, func(a testAsk) { h.told = append(h.told, "refused "+string(a)) })
	if want := []string{"refused 3", "cancel 3-call_1"}; !slices.Equal(h.told, want) {
		t.Errorf("Withdraw tells %q, want %q", h.told, want)
	}
	if !slices.Equal(asks, Asks[testAsk]{"2"}) {
		t.Errorf("%q wait, want the ask that did not match", asks)
	}
}
