package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
)

var _ agent.LimitsTeller = Provider{}

// Limits asks a Claude of its own for the plan's limits, with no turn, so it costs no tokens.
func (c Provider) Limits(ctx context.Context, dir string) ([]agent.Window, error) {
	raw, err := probe(ctx, Exec(c.Environ), dir)
	if err != nil {
		return nil, err
	}
	return c.ReadUsage(raw)
}

// usageWindow is a window of get_usage's answer: utilization from 0 to 100, and its reset as an RFC 3339 time.
type usageWindow struct {
	Utilization *float64 `json:"utilization"`
	ResetsAt    string   `json:"resets_at"`
}

// ReadUsage reads Claude's get_usage answer into its windows. A window Claude gives as null is not in use.
func (c Provider) ReadUsage(raw json.RawMessage) ([]agent.Window, error) {
	var a struct {
		RateLimits struct {
			FiveHour    *usageWindow `json:"five_hour"`
			SevenDay    *usageWindow `json:"seven_day"`
			ModelScoped []struct {
				DisplayName string `json:"display_name"`
				usageWindow
			} `json:"model_scoped"`
			ExtraUsage *struct {
				IsEnabled   bool     `json:"is_enabled"`
				Utilization *float64 `json:"utilization"`
			} `json:"extra_usage"`
		} `json:"rate_limits"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, fmt.Errorf("read Claude's usage answer: %w", err)
	}
	r := a.RateLimits
	var out []agent.Window
	add := func(name, label string, w *usageWindow) {
		if w == nil || w.Utilization == nil {
			return
		}
		out = append(out, agent.Window{Name: name, Label: label, Left: left(*w.Utilization), ResetsAt: resetTime(w.ResetsAt)})
	}
	add(agent.FiveHour, agent.FiveHourLabel, r.FiveHour)
	add(agent.SevenDay, agent.SevenDayLabel, r.SevenDay)
	for _, m := range r.ModelScoped {
		if m.DisplayName != "" {
			add("model:"+m.DisplayName, "Weekly · "+m.DisplayName, &m.usageWindow)
		}
	}
	if x := r.ExtraUsage; x != nil && x.IsEnabled && x.Utilization != nil {
		out = append(out, agent.Window{Name: "spend", Label: "Monthly spend", Left: left(*x.Utilization)})
	}
	return out, nil
}

// rateWindow is a window of a rate_limit event: utilization from 0 to 1, and its reset in unix seconds.
type rateWindow struct {
	Utilization *float64 `json:"utilization"`
	ResetsAt    int64    `json:"resetsAt"`
}

// windowLabels are the windows a rate_limit event names that the modal shows, by name.
var windowLabels = map[string]string{agent.FiveHour: agent.FiveHourLabel, agent.SevenDay: agent.SevenDayLabel}

// ReadRateLimit reads a rate_limit event's rate_limit_info: each window of its unifiedWindows, else the one it names.
func (c Provider) ReadRateLimit(raw json.RawMessage) []agent.Window {
	var info struct {
		RateLimitType  string                `json:"rateLimitType"`
		UnifiedWindows map[string]rateWindow `json:"unifiedWindows"`
		rateWindow
	}
	if json.Unmarshal(raw, &info) != nil {
		return nil
	}
	windows := info.UnifiedWindows
	if len(windows) == 0 {
		windows = map[string]rateWindow{info.RateLimitType: info.rateWindow}
	}
	var out []agent.Window
	for name, w := range windows {
		label, ok := windowLabels[name]
		if !ok || w.Utilization == nil {
			continue
		}
		out = append(out, agent.Window{Name: name, Label: label, Left: left(*w.Utilization * 100), ResetsAt: w.ResetsAt * 1000})
	}
	return out
}

// left is the percent left of a window used to utilization percent, to a hundredth.
func left(utilization float64) float64 {
	return min(100, max(0, math.Round((100-utilization)*100)/100))
}

// resetTime is an RFC 3339 time in unix milliseconds, 0 when it is not one.
func resetTime(s string) int64 {
	at, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return 0
	}
	return at.UnixMilli()
}
