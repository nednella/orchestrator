package codex

import (
	"encoding/json"
	"slices"

	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/usage"
)

// breakdown is what codex counts. The cached tokens, read and written, are part of the input, and the reasoning is part
// of the output.
type breakdown struct {
	Input      int64 `json:"inputTokens"`
	CacheRead  int64 `json:"cachedInputTokens"`
	CacheWrite int64 `json:"cacheWriteInputTokens"`
	Output     int64 `json:"outputTokens"`
	Reasoning  int64 `json:"reasoningOutputTokens"`
}

// used tells of the tokens of a model call. Codex tells the same numbers again when nothing was used, as in a turn that
// the plan refuses, and after a resume those of the run before, under a turn of that run. The plan pays for them, so they
// have no price.
func (c *connection) used(params json.RawMessage) {
	var p struct {
		Turn  string `json:"turnId"`
		Usage struct {
			Total breakdown `json:"total"`
			Last  breakdown `json:"last"`
		} `json:"tokenUsage"`
	}
	if json.Unmarshal(params, &p) != nil {
		return
	}
	c.tellHeld()
	first := !c.counted
	if !first && p.Usage.Total == c.spent {
		return
	}
	c.counted, c.spent, c.totals[p.Turn] = true, p.Usage.Total, p.Usage.Total
	last := p.Usage.Last
	tokens := usage.Tokens{
		Input: max(0, last.Input-last.CacheRead-last.CacheWrite), Output: last.Output,
		CacheRead: last.CacheRead, CacheWrite: last.CacheWrite, Thinking: last.Reasoning,
	}
	tokens.Unpriced = tokens.Total()
	if p.Turn != c.latest || tokens.Unpriced == 0 {
		return
	}
	c.held = &chat.Event{Kind: chat.KindUsage, Model: modelPrefix + c.model, Input: encode(tokens)}
	if !first {
		c.tellHeld()
	}
}

// tellHeld tells of the count that waited, if any.
func (c *connection) tellHeld() {
	if c.held != nil {
		c.host.Event(*c.held)
	}
	c.held = nil
}

// endCount ends the counts of a turn, which failed for the reason failure, nil for none. When the plan refused the turn, a
// count that still waits is what codex had counted before it.
func (c *connection) endCount(failure *turnError) {
	if failure != nil && slices.Contains([]string{`"usageLimitExceeded"`, `"gatewaySpendLimitExceeded"`}, string(failure.Info)) {
		c.held = nil
	}
	c.tellHeld()
}
