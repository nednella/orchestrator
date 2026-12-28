// Package limits keeps the limits of the plan of each agent: what the agent answers through a live thread's host or to a
// command of its own, and what the rate_limit events of its turns tell.
package limits

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nednella/orchestrator/desktop/threads"
	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/host"
)

const (
	// every is how often a live thread's host is asked without the owner asking, and how long a good answer stands
	// before the owner's ask with no live thread asks again.
	every = 5 * time.Minute
	// checkEvery is how often the loop looks whether the last ask is older than every.
	checkEvery = time.Minute
)

// Limits are one provider's plan limits as last read: Provider is its id and ProviderLabel its name for the owner. At is when a value last came, in unix milliseconds, 0 before any.
// Unsupported says that this version of the agent does not tell its limits, so the windows are only what turns told of;
// Error is why the latest read failed, "" when it did not.
type Limits struct {
	Provider      string         `json:"provider"`
	ProviderLabel string         `json:"providerLabel"`
	Windows       []agent.Window `json:"windows"`
	At            int64          `json:"at"`
	Unsupported   bool           `json:"unsupported"`
	Error         string         `json:"error"`
}

// Threads is the thread list; a live one's host is asked for the usage.
type Threads interface {
	Chats() []threads.Chat
}

// Asker asks the host at socket for the agent's own report of its usage, as host.Usage does.
type Asker func(ctx context.Context, socket string) (json.RawMessage, error)

// Tracker keeps the latest plan limits of the agent and tells the front end of each change as the limits event.
type Tracker struct {
	agent   agent.Provider
	threads Threads
	ask     Asker
	dir     string // the folder the agent's own command gets for itself
	emit    func(string, any)
	now     func() time.Time

	// reading holds one token per read in flight: one read, and so one probe, at a time.
	reading chan struct{}
	// emitting is taken before mu and held through the emit, so the limits events go out in the order their values
	// were taken.
	emitting sync.Mutex

	mu      sync.Mutex
	limits  Limits
	windows map[window]agent.Window
	fetched time.Time // when the latest good answer came
	asked   time.Time // when a live thread's agent was last asked, through its host or by the command
}

// window names one window of a plan.
type window struct{ group, name string }

// NewTracker tracks the limits of the agent p: it asks a live thread's host with ask when p's threads tell them, and else
// p itself, which gets dir.
func NewTracker(p agent.Provider, threads Threads, ask Asker, dir string, emit func(string, any)) *Tracker {
	return &Tracker{agent: p, threads: threads, ask: ask, dir: dir, emit: emit, now: time.Now, reading: make(chan struct{}, 1), windows: map[window]agent.Window{}}
}

// Run asks for the limits at once and then whenever the last ask is 5 minutes old, until ctx ends. It asks nothing while
// no thread of the agent runs: nothing is on screen to keep fresh.
func (t *Tracker) Run(ctx context.Context) {
	tick := time.NewTicker(checkEvery)
	defer tick.Stop()
	for {
		t.read(ctx, false)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Refresh is the owner's ask: a live thread's host that tells the limits is asked at once, and else the agent itself
// unless the values are under 5 minutes old. The error is only ctx's, should it end before the read could start.
func (t *Tracker) Refresh(ctx context.Context) (Limits, error) {
	if err := t.read(ctx, true); err != nil {
		return t.Limits(), fmt.Errorf("read the plan limits: %w", err)
	}
	return t.Limits(), nil
}

// read asks for the limits, one read at a time. Without the owner's ask it asks at most every 5 minutes, whatever was
// answered, and only while a thread of the agent runs. An agent whose threads tell the limits is asked itself only at
// the owner's ask, with no such thread; a host from before the usage op is passed over for the next thread's.
func (t *Tracker) read(ctx context.Context, owner bool) error {
	select {
	case t.reading <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-t.reading }()
	sockets := t.liveSockets()
	if !owner && (len(sockets) == 0 || t.within(&t.asked)) {
		return nil
	}
	teller, tells := t.agent.(agent.LimitsTeller)
	if tells && len(sockets) > 0 {
		t.nowAsked()
		for _, socket := range sockets {
			raw, err := t.ask(ctx, socket)
			if errors.Is(err, host.ErrHostTooOld) {
				continue
			}
			var windows []agent.Window
			if err == nil {
				windows, err = teller.ReadUsage(raw)
			}
			t.take(windows, err)
			return nil
		}
	}
	if tells && !owner || t.within(&t.fetched) {
		return nil
	}
	if !tells {
		t.nowAsked()
	}
	t.take(t.agent.Limits(ctx, t.dir))
	return nil
}

func (t *Tracker) nowAsked() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.asked = t.now()
}

// liveSockets are the host sockets of the live threads that run the agent.
func (t *Tracker) liveSockets() []string {
	var out []string
	for _, c := range t.threads.Chats() {
		if c.Live && !c.Deleting && c.Socket != "" && c.Agent.Provider == t.agent.Name() {
			out = append(out, c.Socket)
		}
	}
	return out
}

// within says whether the time at is set and under 5 minutes ago.
func (t *Tracker) within(at *time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return !at.IsZero() && t.now().Sub(*at) < every
}

// take keeps what a read gave. An answer with windows replaces the windows held and counts as fresh. An answer with
// none, as when Claude gives every window as null, keeps the windows turns told of and is not fresh; nor are a failure
// and an agent that does not tell its limits, which keep them too. What is not fresh is read again at the next ask.
func (t *Tracker) take(windows []agent.Window, err error) {
	t.change(func(now time.Time) bool {
		var unsupported *agent.Unsupported
		switch {
		case errors.Is(err, host.ErrNoUsage) || errors.As(err, &unsupported):
			t.limits.Unsupported, t.limits.Error = true, ""
		case err != nil:
			t.limits.Error = err.Error()
		default:
			t.limits.Unsupported, t.limits.Error = false, ""
			if len(windows) == 0 {
				break
			}
			clear(t.windows)
			t.hold(windows)
			t.limits.At, t.fetched = now.UnixMilli(), now
		}
		return true
	})
}

// hold needs mu.
func (t *Tracker) hold(windows []agent.Window) {
	for _, w := range windows {
		t.windows[window{w.Group, w.Name}] = w
	}
}

// change runs fn under mu with the time, then sends the limits event when fn says they changed. The events go out in
// the order the changes were made.
func (t *Tracker) change(fn func(now time.Time) bool) {
	t.emitting.Lock()
	defer t.emitting.Unlock()
	t.mu.Lock()
	changed := fn(t.now())
	l := t.limitsLocked()
	t.mu.Unlock()
	if changed {
		t.emit("limits", l)
	}
}

// Seen takes a rate_limit event that a turn of the agent provider streamed and updates the windows it names. An event of
// another agent than the tracked one is of another plan. No provider is Claude, as in a start event.
func (t *Tracker) Seen(provider string, e chat.Event) {
	teller, ok := t.agent.(agent.LimitsTeller)
	if !ok || cmp.Or(provider, t.agent.Name()) != t.agent.Name() {
		return
	}
	windows := teller.ReadRateLimit(e.Input)
	if len(windows) == 0 {
		return
	}
	t.change(func(now time.Time) bool {
		t.hold(windows)
		t.limits.At = now.UnixMilli()
		return true
	})
}

// Limits are the plan limits as last read.
func (t *Tracker) Limits() Limits {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.limitsLocked()
}

// limitsLocked needs mu. The windows of a group come session, weekly, each model's weekly by name, then spend.
func (t *Tracker) limitsLocked() Limits {
	l := t.limits
	l.Provider, l.ProviderLabel = t.agent.Name(), t.agent.Label()
	l.Windows = make([]agent.Window, 0, len(t.windows))
	for _, w := range t.windows {
		l.Windows = append(l.Windows, w)
	}
	slices.SortFunc(l.Windows, func(a, b agent.Window) int {
		return cmp.Or(strings.Compare(a.Group, b.Group), cmp.Compare(rank(a.Name), rank(b.Name)), strings.Compare(a.Name, b.Name))
	})
	return l
}

func rank(name string) int {
	switch {
	case name == agent.FiveHour:
		return 0
	case name == agent.SevenDay:
		return 1
	case strings.HasPrefix(name, "model:"):
		return 2
	}
	return 3
}
