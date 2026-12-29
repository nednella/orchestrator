package codex

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/chat"
)

// usageLimit is how long codex may take to tell the plan's limits, for which it asks OpenAI.
const usageLimit = 15 * time.Second

// mainLimit is codex's id of the limit that is for all of its models but those with one of their own.
const mainLimit = "codex"

// Limits asks a codex of its own for the plan's limits, which uses none of them.
func (p Provider) Limits(ctx context.Context, _ string) ([]agent.Window, error) {
	var answer json.RawMessage
	err := p.ask(ctx, usageLimit, func(call caller, done func(error)) {
		askLimits(call, func(r json.RawMessage, err error) {
			answer = r
			done(err)
		})
	})
	if err != nil {
		return nil, err
	}
	return p.ReadUsage(answer)
}

func askLimits(call caller, done func(json.RawMessage, error)) {
	call("account/rateLimits/read", struct{}{}, done)
}

// Usage asks codex for the plan's limits once its thread is open.
func (c *connection) Usage(ctx context.Context) (json.RawMessage, error) {
	type reply struct {
		answer json.RawMessage
		err    error
	}
	replies := make(chan reply, 1)
	ask := func() { askLimits(c.call, func(r json.RawMessage, err error) { replies <- reply{r, err} }) }
	err := c.rpc.Do(func() {
		if !c.ready {
			c.onReady = append(c.onReady, ask)
			return
		}
		ask()
	})
	if err != nil {
		return nil, err
	}
	select {
	case r := <-replies:
		return r.answer, r.err
	case <-ctx.Done():
		return nil, errors.New("Codex did not tell its plan limits in time")
	}
}

// limited passes on what codex tells of the plan's limits during a turn.
func (c *connection) limited(params json.RawMessage) {
	c.host.Event(chat.Event{Kind: chat.KindRateLimit, Input: params})
}

// limit is one of the plan's limits, over one or two windows of time.
type limit struct {
	ID        string       `json:"limitId"`
	Name      string       `json:"limitName"`
	Primary   *limitWindow `json:"primary"`
	Secondary *limitWindow `json:"secondary"`
}

// limitWindow has its length in minutes and its reset in unix seconds, 0 when codex does not say.
type limitWindow struct {
	Used     float64 `json:"usedPercent"`
	Minutes  int64   `json:"windowDurationMins"`
	ResetsAt int64   `json:"resetsAt"`
}

// ReadUsage reads the answer to account/rateLimits/read, which has the limit of an older protocol beside the list.
func (p Provider) ReadUsage(answer json.RawMessage) ([]agent.Window, error) {
	var a struct {
		Only limit            `json:"rateLimits"`
		ByID map[string]limit `json:"rateLimitsByLimitId"`
	}
	if err := json.Unmarshal(answer, &a); err != nil {
		return nil, fmt.Errorf("read Codex's limits: %w", err)
	}
	if len(a.ByID) == 0 {
		return a.Only.windows(), nil
	}
	var windows []agent.Window
	for _, id := range slices.Sorted(maps.Keys(a.ByID)) {
		windows = append(windows, a.ByID[id].windows()...)
	}
	return windows, nil
}

// ReadRateLimit reads an account/rateLimits/updated, which names what changed. It may leave out the name of a limit,
// under which the window is known, so one of another limit than the main one then waits for the next read.
func (p Provider) ReadRateLimit(info json.RawMessage) []agent.Window {
	var update struct {
		Limit limit `json:"rateLimits"`
	}
	if json.Unmarshal(info, &update) != nil || !update.Limit.isMain() && update.Limit.Name == "" {
		return nil
	}
	return update.Limit.windows()
}

func (l limit) isMain() bool { return l.ID == "" || l.ID == mainLimit }

func (l limit) windows() []agent.Window {
	group := ""
	if !l.isMain() {
		group = cmp.Or(l.Name, l.ID)
	}
	var windows []agent.Window
	for _, w := range []*limitWindow{l.Primary, l.Secondary} {
		if w == nil {
			continue
		}
		name, label := span(w.Minutes)
		windows = append(windows, agent.Window{Group: group, Name: name, Label: label, Left: min(100, max(0, 100-w.Used)), ResetsAt: w.ResetsAt * 1000})
	}
	return windows
}

// span is the name and the label of a window by its length, which differs from plan to plan.
func span(minutes int64) (name, label string) {
	const hour, day = 60, 24 * 60
	switch {
	case minutes == 5*hour:
		return agent.FiveHour, agent.FiveHourLabel
	case minutes == 7*day:
		return agent.SevenDay, agent.SevenDayLabel
	case minutes <= 0:
		return "limit", "Limit"
	case minutes%day == 0:
		label = count(minutes/day, "day")
	case minutes%hour == 0:
		label = count(minutes/hour, "hour")
	default:
		label = count(minutes, "minute")
	}
	return fmt.Sprintf("minutes:%d", minutes), label
}

func count(n int64, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return fmt.Sprintf("%d %ss", n, unit)
}
