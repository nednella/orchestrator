package agy

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
)

// usageLimit is how long agy may take to tell the plan's limits: its command asks Google for them.
const usageLimit = 15 * time.Second

// Limits has agy's command tell the plan's limits, which uses none of them.
func (p Provider) Limits(ctx context.Context, _ string) ([]agent.Window, error) {
	out, err := p.run(ctx, usageLimit, "usage", "--json")
	if err != nil {
		return nil, err
	}
	return readLimits(out)
}

// otherVendors begins the id of each limit for the models of Claude and GPT, which the app does not show.
const otherVendors = "3p-"

// known are the limits of Gemini that every plan of agy's has, by agy's id, as the owner sees them called.
var known = map[string]agent.Window{
	"gemini-5h":     {Group: "Gemini models", Name: agent.FiveHour, Label: agent.FiveHourLabel},
	"gemini-weekly": {Group: "Gemini models", Name: agent.SevenDay, Label: agent.SevenDayLabel},
}

// readLimits reads the answer of `agy usage --json`. agy leaves out what it does not know: a limit with nothing said of
// what is left of it is not shown, and one that is not known keeps agy's own names.
func readLimits(out []byte) ([]agent.Window, error) {
	var answer struct {
		Command struct {
			Data struct {
				Groups []struct {
					Name    string `json:"name"`
					Buckets []struct {
						ID     string          `json:"id"`
						Name   string          `json:"name"`
						Window string          `json:"window"`
						Left   *float64        `json:"remaining_fraction"`
						Resets json.RawMessage `json:"reset_time"`
					} `json:"buckets"`
				} `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}
	if err := json.Unmarshal(out, &answer); err != nil {
		return nil, fmt.Errorf("read agy's usage answer: %w", err)
	}
	if len(answer.Command.Data.Groups) == 0 {
		return nil, errors.New("agy usage tells no limits")
	}
	var windows []agent.Window
	for _, g := range answer.Command.Data.Groups {
		for _, b := range g.Buckets {
			if b.Left == nil || strings.HasPrefix(b.ID, otherVendors) {
				continue
			}
			w, ok := known[b.ID]
			if !ok {
				w = agent.Window{Group: g.Name, Name: cmp.Or(b.ID, b.Window), Label: cmp.Or(b.Name, b.ID)}
			}
			w.Left = min(100, max(0, math.Round(*b.Left*10000)/100))
			var resets time.Time
			if json.Unmarshal(b.Resets, &resets) == nil && !resets.IsZero() {
				w.ResetsAt = resets.UnixMilli()
			}
			windows = append(windows, w)
		}
	}
	return windows, nil
}
