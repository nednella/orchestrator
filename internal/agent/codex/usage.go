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

// tally is what codex has counted for one agent.
type tally struct {
	// spent is the total so far, which is not known until counted is set.
	spent   breakdown
	counted bool
	// held is the first count while spent was not known: it may be all of an earlier run's or of a fork's source, so it
	// waits for the next count or the end of the turn.
	held *chat.Event
}

// used tells of the tokens of a model call. Codex tells the same numbers again when nothing was used, as in a turn that
// the plan refuses, and after a resume those of the run before, under a turn of that run. Each agent has a count of its
// own. The plan pays for them all, so they have no price. Those of a subagent whose model codex did not tell name none.
func (c *connection) used(by *subagent, params json.RawMessage) {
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
	n, latest, model := &c.tally, c.latest, c.model
	if by != nil {
		n, latest, model = &by.tally, by.turn, by.model
	}
	if model != "" {
		model = modelPrefix + model
	}
	c.tellHeld(n)
	first := !n.counted
	if !first && p.Usage.Total == n.spent {
		return
	}
	n.counted, n.spent, c.totals[p.Turn] = true, p.Usage.Total, p.Usage.Total
	last := p.Usage.Last
	tokens := usage.Tokens{
		Input: max(0, last.Input-last.CacheRead-last.CacheWrite), Output: last.Output,
		CacheRead: last.CacheRead, CacheWrite: last.CacheWrite, Thinking: last.Reasoning,
	}
	tokens.Unpriced = tokens.Total()
	if p.Turn != latest || tokens.Unpriced == 0 {
		return
	}
	n.held = &chat.Event{Kind: chat.KindUsage, Model: model, Input: encode(tokens), Agent: by.agentCall()}
	if !first {
		c.tellHeld(n)
	}
}

// tellHeld tells of the count that waited in n, if any.
func (c *connection) tellHeld(n *tally) {
	if n.held != nil {
		c.host.Event(*n.held)
	}
	n.held = nil
}

// endCount ends the counts of a turn, which failed for the reason failure, nil for none. When the plan refused the turn, a
// count that still waits is what codex had counted before it.
func (c *connection) endCount(n *tally, failure *turnError) {
	if failure != nil && slices.Contains([]string{`"usageLimitExceeded"`, `"gatewaySpendLimitExceeded"`}, string(failure.Info)) {
		n.held = nil
	}
	c.tellHeld(n)
}
