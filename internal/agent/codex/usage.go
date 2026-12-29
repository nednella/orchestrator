package codex

import (
	"encoding/json"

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

// used tells of the tokens of a model call. Codex tells the same numbers again when nothing was used, and after a resume
// those of the run before, under a turn of that run. The plan pays for them, so they have no price.
func (c *connection) used(params json.RawMessage) {
	var p struct {
		Turn  string `json:"turnId"`
		Usage struct {
			Total breakdown `json:"total"`
			Last  breakdown `json:"last"`
		} `json:"tokenUsage"`
	}
	if json.Unmarshal(params, &p) != nil || p.Usage.Total == c.spent {
		return
	}
	c.spent = p.Usage.Total
	last := p.Usage.Last
	tokens := usage.Tokens{
		Input: max(0, last.Input-last.CacheRead-last.CacheWrite), Output: last.Output,
		CacheRead: last.CacheRead, CacheWrite: last.CacheWrite, Thinking: last.Reasoning,
	}
	tokens.Unpriced = tokens.Total()
	if p.Turn != c.latest || tokens.Unpriced == 0 {
		return
	}
	c.host.Event(chat.Event{Kind: chat.KindUsage, Model: modelPrefix + c.model, Input: encode(tokens)})
}
