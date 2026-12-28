package limits

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/nednella/orchestrator/desktop/threads"
	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/claude"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/host"
)

// fakeThreads are the threads with the live ones given.
type fakeThreads []threads.Chat

func (t fakeThreads) Chats() []threads.Chat { return t }

var runsClaude = threads.Agent{Provider: "claude"}

var oneLive = fakeThreads{{ID: "main/abcdefgh", Socket: "/tmp/h.sock", Live: true, Agent: runsClaude}}

// clock is a time the test moves.
type clock struct {
	mu sync.Mutex
	at time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

// asker answers each ask with its answer and error, and counts the asks.
type asker struct {
	mu      sync.Mutex
	asked   []string
	answer  string
	err     error
	onceErr error // the first ask's error, before err
}

func (a *asker) ask(_ context.Context, socket string) (json.RawMessage, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.asked = append(a.asked, socket)
	if a.onceErr != nil {
		err := a.onceErr
		a.onceErr = nil
		return nil, err
	}
	return json.RawMessage(a.answer), a.err
}

func (a *asker) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.asked)
}

const weekly96 = `{"rate_limits":{"five_hour":null,"seven_day":{"utilization":96,"resets_at":"2026-11-30T22:59:59.804611+00:00"}}}`

// plan is Claude, whose threads tell the limits, with an answer of its own to Limits, which it gives after delay.
type plan struct {
	claude.Provider
	windows []agent.Window
	err     error
	delay   time.Duration

	mu                  sync.Mutex
	asks, running, most int
}

func (p *plan) Limits(context.Context, string) ([]agent.Window, error) {
	p.mu.Lock()
	p.asks++
	p.running++
	p.most = max(p.most, p.running)
	p.mu.Unlock()
	time.Sleep(p.delay)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.running--
	return p.windows, p.err
}

func (p *plan) asked() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.asks
}

// silent is an agent whose threads tell nothing of the limits.
type silent struct{ agent.Provider }

var weekly = []agent.Window{{Name: "seven_day", Label: "Weekly", Left: 4, ResetsAt: 1796079599804}}

// tracker is a Tracker of p on fakeThreads and ask, at a clock the test moves, that records what it emits.
func tracker(t *testing.T, p agent.Provider, th Threads, ask Asker) (*Tracker, *clock, func() []Limits) {
	t.Helper()
	var mu sync.Mutex
	var emitted []Limits
	tr := NewTracker(p, th, ask, filepath.Join(t.TempDir(), "usage-probe"), func(name string, payload any) {
		if name != "limits" {
			t.Errorf("emitted %q", name)
		}
		mu.Lock()
		defer mu.Unlock()
		emitted = append(emitted, payload.(Limits))
	})
	c := &clock{at: time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)}
	tr.now = c.now
	return tr, c, func() []Limits {
		mu.Lock()
		defer mu.Unlock()
		return append([]Limits(nil), emitted...)
	}
}

func TestRateLimitEventUpdatesAWindow(t *testing.T) {
	t.Parallel()
	session := agent.Window{Name: "five_hour", Label: "Session", Left: 80, ResetsAt: 1795705200000}
	weekly := agent.Window{Name: "seven_day", Label: "Weekly", Left: 60, ResetsAt: 1796079600000}
	for _, tt := range []struct {
		name string
		info string
		want []agent.Window
	}{
		{"the recorded event", `{"status":"allowed_warning","resetsAt":1796079600,"rateLimitType":"seven_day","utilization":0.96,"unifiedWindows":{"seven_day":{"utilization":0.96,"resetsAt":1796079600,"status":"allowed_warning"}}}`,
			[]agent.Window{session, {Name: "seven_day", Label: "Weekly", Left: 4, ResetsAt: 1796079600000}}},
		{"no unified windows", `{"rateLimitType":"five_hour","utilization":0.5,"resetsAt":1796140800}`,
			[]agent.Window{{Name: "five_hour", Label: "Session", Left: 50, ResetsAt: 1796140800000}, weekly}},
		{"a window the modal does not show", `{"rateLimitType":"overage","utilization":0.5,"resetsAt":1796140800}`, nil},
		{"no utilization", `{"rateLimitType":"seven_day","resetsAt":1796140800}`, nil},
		{"not JSON", `{`, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := &asker{answer: `{"rate_limits":{"five_hour":{"utilization":20,"resets_at":"2026-11-26T15:00:00Z"},"seven_day":{"utilization":40,"resets_at":"2026-11-30T23:00:00Z"}}}`}
			tr, c, emitted := tracker(t, &plan{}, oneLive, a.ask)
			if _, err := tr.Refresh(context.Background()); err != nil {
				t.Fatal(err)
			}
			read, before := tr.Limits(), len(emitted())
			c.add(time.Minute)
			tr.Seen("claude", chat.Event{Kind: chat.KindRateLimit, Input: json.RawMessage(tt.info)})
			got := tr.Limits()
			if tt.want == nil {
				if !reflect.DeepEqual(got, read) || len(emitted()) != before {
					t.Errorf("limits = %+v, want them as read, %+v, and no event", got, read)
				}
				return
			}
			if !reflect.DeepEqual(got.Windows, tt.want) {
				t.Errorf("windows = %+v, want %+v", got.Windows, tt.want)
			}
			if n := len(emitted()) - before; n != 1 || got.At != c.now().UnixMilli() {
				t.Errorf("emitted %d, at %d; want one limits event, at the event's time", n, got.At)
			}
		})
	}
}

func TestLimitsRefreshAtMostEveryFiveMinutes(t *testing.T) {
	t.Parallel()
	a := &asker{answer: weekly96}
	tr, c, _ := tracker(t, &plan{}, oneLive, a.ask)
	ctx := context.Background()
	steps := []struct {
		name  string
		after time.Duration
		owner bool
		asks  int
	}{
		{"the loop's first look", 0, false, 1},
		{"a minute on", time.Minute, false, 1},
		{"just under five minutes on", 4*time.Minute - time.Second, false, 1},
		{"five minutes on", time.Second, false, 2},
		{"the owner's ask while fresh", time.Second, true, 3},
		{"the loop after the owner's ask", time.Minute, false, 3},
	}
	for _, s := range steps {
		c.add(s.after)
		if err := tr.read(ctx, s.owner); err != nil {
			t.Fatal(err)
		}
		if got := a.count(); got != s.asks {
			t.Fatalf("%s: %d asks, want %d", s.name, got, s.asks)
		}
	}
	if a.asked[0] != "/tmp/h.sock" {
		t.Errorf("asked %q, want the live thread's host", a.asked[0])
	}
}

func TestAFailedAskWaitsFiveMinutesToo(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		answer string
		err    error
	}{
		{"an error", "", errors.New("refused")},
		{"no plan limits", `{"rate_limits_available":false}`, nil},
		{"no get_usage", "", host.ErrNoUsage},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := &asker{answer: tt.answer, err: tt.err}
			tr, c, _ := tracker(t, &plan{}, oneLive, a.ask)
			for range 5 {
				if err := tr.read(context.Background(), false); err != nil {
					t.Fatal(err)
				}
				c.add(time.Minute - time.Second)
			}
			if a.count() != 1 {
				t.Errorf("%d asks in under five minutes, want one", a.count())
			}
		})
	}
}

func TestRunAsksAtOnceAndStopsWithItsContext(t *testing.T) {
	t.Parallel()
	a := &asker{answer: weekly96}
	tr, _, _ := tracker(t, &plan{}, oneLive, a.ask)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		tr.Run(ctx)
		close(done)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for a.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop with its context")
	}
	if a.count() != 1 {
		t.Errorf("%d asks, want one at the start", a.count())
	}
}

func TestAReadThatFailsKeepsTheWindows(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name        string
		err         error
		answer      string
		unsupported bool
		errText     string
	}{
		{"Claude does not know get_usage", fmt.Errorf("host at /tmp/h.sock: %w", host.ErrNoUsage), "", true, ""},
		{"the host cannot be reached", errors.New("reach host at /tmp/h.sock: refused"), "", false, "reach host at /tmp/h.sock: refused"},
		{"an answer that is not JSON", nil, "{", false, "read Claude's usage answer: unexpected end of JSON input"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := &asker{answer: tt.answer, err: tt.err}
			tr, _, _ := tracker(t, &plan{}, oneLive, a.ask)
			tr.Seen("claude", chat.Event{Kind: chat.KindRateLimit, Input: json.RawMessage(`{"rateLimitType":"seven_day","utilization":0.5,"resetsAt":1796079600}`)})
			got, err := tr.Refresh(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			want := []agent.Window{{Name: "seven_day", Label: "Weekly", Left: 50, ResetsAt: 1796079600000}}
			if got.Unsupported != tt.unsupported || got.Error != tt.errText || !reflect.DeepEqual(got.Windows, want) {
				t.Errorf("limits = %+v, want unsupported %v, error %q and the stream's window", got, tt.unsupported, tt.errText)
			}
			if _, err := tr.Refresh(context.Background()); err != nil || a.count() != 2 {
				t.Errorf("%d asks, %v; want the next refresh to ask again", a.count(), err)
			}
		})
	}
}

func TestAnotherAgentsThreadTellsNothingOfTheLimits(t *testing.T) {
	t.Parallel()
	other := threads.Chat{ID: "main/otherone", Socket: "/tmp/other.sock", Live: true, Agent: threads.Agent{Provider: "other"}}
	a := &asker{answer: weekly96}
	tr, _, emitted := tracker(t, &plan{}, fakeThreads{other, oneLive[0]}, a.ask)
	event := chat.Event{Kind: chat.KindRateLimit, Input: json.RawMessage(`{"rateLimitType":"five_hour","utilization":0.5,"resetsAt":1796079600}`)}
	tr.Seen("other", event)
	if got := emitted(); len(got) != 0 {
		t.Errorf("emitted %+v for another agent's event", got)
	}
	if _, err := tr.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a.asked, []string{oneLive[0].Socket}) {
		t.Errorf("asked %q, want only Claude's thread", a.asked)
	}
	tr.Seen("", event)
	if got := tr.Limits().Windows; len(got) != 2 {
		t.Errorf("windows = %+v, want the one of a run whose start names no agent too", got)
	}

	p := &plan{windows: weekly}
	tr, _, _ = tracker(t, p, fakeThreads{other}, a.ask)
	if got, err := tr.Refresh(context.Background()); err != nil || got.Provider != "claude" || got.Unsupported || len(got.Windows) != 1 {
		t.Errorf("limits = %+v, %v; want the probe's answer", got, err)
	}
	if starts := p.asked(); starts != 1 {
		t.Errorf("%d probes, want one with only another agent's thread live", starts)
	}
}

func TestAGoodReadClearsAnError(t *testing.T) {
	t.Parallel()
	a := &asker{answer: weekly96, onceErr: errors.New("refused")}
	tr, _, _ := tracker(t, &plan{}, oneLive, a.ask)
	if l, _ := tr.Refresh(context.Background()); l.Error != "refused" {
		t.Fatalf("limits = %+v, want the error", l)
	}
	if l, _ := tr.Refresh(context.Background()); l.Error != "" || len(l.Windows) != 1 || l.Windows[0].Name != "seven_day" {
		t.Errorf("limits = %+v, want the windows and no error", l)
	}
}

func TestRefreshWaitsOnlyAsLongAsItsContext(t *testing.T) {
	t.Parallel()
	tr, _, _ := tracker(t, &plan{}, fakeThreads{}, nil)
	tr.reading <- struct{}{}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := tr.Refresh(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want the context's", err)
	}
}

func TestLimitsAreNeverNil(t *testing.T) {
	t.Parallel()
	tr, _, _ := tracker(t, &plan{}, fakeThreads{}, nil)
	if got := tr.Limits(); got.Windows == nil || len(got.Windows) != 0 {
		t.Errorf("windows = %#v, want []", got.Windows)
	}
}

func TestLimitsNameTheirProvider(t *testing.T) {
	t.Parallel()
	tr, _, _ := tracker(t, &plan{}, fakeThreads{}, nil)
	if got := tr.Limits(); got.Provider != "claude" || got.ProviderLabel != "Claude" {
		t.Errorf("provider = %q, %q, want claude, Claude", got.Provider, got.ProviderLabel)
	}
}

func TestANullAnswerKeepsTheStreamsWindows(t *testing.T) {
	t.Parallel()
	a := &asker{answer: `{"rate_limits":{"five_hour":null,"seven_day":null,"model_scoped":[],"extra_usage":{"is_enabled":false}}}`}
	tr, _, _ := tracker(t, &plan{}, oneLive, a.ask)
	tr.Seen("claude", chat.Event{Kind: chat.KindRateLimit, Input: json.RawMessage(`{"rateLimitType":"seven_day","utilization":0.5,"resetsAt":1796079600}`)})
	got, err := tr.Refresh(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []agent.Window{{Name: "seven_day", Label: "Weekly", Left: 50, ResetsAt: 1796079600000}}
	if !reflect.DeepEqual(got.Windows, want) || got.Error != "" || got.Unsupported {
		t.Errorf("limits = %+v, want the stream's window kept", got)
	}
	if tr.within(&tr.fetched) {
		t.Error("an answer with no window counts as fresh")
	}
}

func TestAnOlderHostIsPassedOver(t *testing.T) {
	t.Parallel()
	two := fakeThreads{{ID: "main/oldhost1", Socket: "/tmp/old.sock", Live: true, Agent: runsClaude}, {ID: "main/newhost1", Socket: "/tmp/new.sock", Live: true, Agent: runsClaude}}
	var asked []string
	ask := func(_ context.Context, socket string) (json.RawMessage, error) {
		asked = append(asked, socket)
		if socket == "/tmp/old.sock" {
			return nil, fmt.Errorf("host at %s: %w", socket, host.ErrHostTooOld)
		}
		return json.RawMessage(weekly96), nil
	}
	p := &plan{windows: weekly}
	tr, _, _ := tracker(t, p, two, ask)
	got, err := tr.Refresh(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Windows) != 1 || got.Error != "" || !reflect.DeepEqual(asked, []string{"/tmp/old.sock", "/tmp/new.sock"}) {
		t.Errorf("limits = %+v after asking %q, want the second host's answer", got, asked)
	}
	if starts := p.asked(); starts != 0 {
		t.Errorf("%d probes, want none while a host answers", starts)
	}

	// With every live host too old, the owner's ask probes.
	tr, _, _ = tracker(t, p, fakeThreads{two[0]}, ask)
	if got, err := tr.Refresh(context.Background()); err != nil || len(got.Windows) != 1 || got.Error != "" {
		t.Errorf("limits = %+v, %v; want the probe's answer", got, err)
	}
	if starts := p.asked(); starts != 1 {
		t.Errorf("%d probes, want one", starts)
	}
}

func TestLimitsEventsComeInOrder(t *testing.T) {
	t.Parallel()
	tr, _, emitted := tracker(t, &plan{}, fakeThreads{}, nil)
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			info := fmt.Sprintf(`{"rateLimitType":"five_hour","utilization":%v,"resetsAt":1796079600}`, float64(i)/100)
			tr.Seen("claude", chat.Event{Kind: chat.KindRateLimit, Input: json.RawMessage(info)})
		})
	}
	wg.Wait()
	sent := emitted()
	if len(sent) != 50 || !reflect.DeepEqual(sent[len(sent)-1], tr.Limits()) {
		t.Errorf("the last of %d limits events is %+v, want the limits as they are, %+v", len(sent), sent[len(sent)-1], tr.Limits())
	}
}

func TestTheAgentIsAskedOnlyWhenItsValuesAreOld(t *testing.T) {
	t.Parallel()
	live := oneLive
	asleep := fakeThreads{{ID: "main/settled", Socket: "/tmp/s.sock", Agent: runsClaude}}
	type step struct {
		name  string
		after time.Duration
		owner bool
		asks  int
	}
	for _, tt := range []struct {
		name    string
		threads fakeThreads
		tells   bool // whether its threads tell the limits
		steps   []step
	}{
		{"no thread runs", asleep, true, []step{
			{"the owner's first ask", 0, true, 1},
			{"the owner's ask four minutes on", 4 * time.Minute, true, 1},
			{"the loop, values stale", 2 * time.Minute, false, 1},
			{"the owner's ask, values stale", 0, true, 2},
		}},
		{"a thread runs that tells nothing", live, false, []step{
			{"the loop's first look", 0, false, 1},
			{"the loop four minutes on", 4 * time.Minute, false, 1},
			{"the owner's ask while fresh", 0, true, 1},
			{"the loop five minutes on", time.Minute, false, 2},
			{"the owner's ask, values stale", 6 * time.Minute, true, 3},
			{"the loop after the owner's ask", time.Minute, false, 3},
		}},
		{"no thread runs of one whose threads tell nothing", asleep, false, []step{
			{"the loop", 0, false, 0},
			{"the owner's ask", 0, true, 1},
			{"the loop, values stale", time.Hour, false, 1},
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := &plan{windows: weekly}
			var of agent.Provider = p
			if !tt.tells {
				of = silent{p}
			}
			tr, c, _ := tracker(t, of, tt.threads, nil)
			for _, s := range tt.steps {
				c.add(s.after)
				if err := tr.read(t.Context(), s.owner); err != nil {
					t.Fatal(err)
				}
				if got := p.asked(); got != s.asks {
					t.Fatalf("%s: asked %d times, want %d", s.name, got, s.asks)
				}
			}
			if got := tr.Limits(); !reflect.DeepEqual(got.Windows, weekly) {
				t.Errorf("windows = %+v, want the agent's", got.Windows)
			}
		})
	}
}

func TestAFailureIsAskedAgainAndKeepsTheLastValues(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name        string
		err         error
		errText     string
		unsupported bool
	}{
		{"an error", errors.New("not signed in"), "not signed in", false},
		{"an agent that does not tell its limits", &agent.Unsupported{Reason: "too old"}, "", true},
		{"no windows", nil, "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := &plan{windows: weekly}
			tr, c, _ := tracker(t, silent{p}, oneLive, nil)
			first, _ := tr.Refresh(t.Context())
			p.windows, p.err = nil, tt.err
			c.add(every)
			for range 2 {
				got, err := tr.Refresh(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got.Windows, weekly) || got.At != first.At || got.Error != tt.errText || got.Unsupported != tt.unsupported {
					t.Errorf("limits = %+v, want the last values, error %q, unsupported %v", got, tt.errText, tt.unsupported)
				}
			}
			if p.asked() != 3 {
				t.Errorf("asked %d times, want again at each ask of the owner's", p.asked())
			}
			for range 4 {
				c.add(time.Minute)
				if err := tr.read(t.Context(), false); err != nil {
					t.Fatal(err)
				}
			}
			if p.asked() != 3 {
				t.Errorf("asked %d times, want the loop to wait five minutes after a failure", p.asked())
			}
		})
	}
}

func TestALiveThreadIsAskedSoonAfterAFailedProbe(t *testing.T) {
	t.Parallel()
	a := &asker{answer: weekly96}
	live := fakeThreads{{ID: "main/abcdefgh", Socket: "/tmp/h.sock", Agent: runsClaude}}
	tr, c, _ := tracker(t, &plan{err: errors.New("no answer")}, live, a.ask)
	if got, _ := tr.Refresh(t.Context()); got.Error != "no answer" {
		t.Fatalf("limits = %+v, want the probe's failure", got)
	}
	live[0].Live = true
	c.add(time.Minute)
	if err := tr.read(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if got := tr.Limits(); a.count() != 1 || got.Error != "" || !reflect.DeepEqual(got.Windows, weekly) {
		t.Errorf("limits = %+v after %d asks, want the thread's answer", got, a.count())
	}
}

func TestOneAskAtATime(t *testing.T) {
	t.Parallel()
	p := &plan{windows: weekly, delay: 100 * time.Millisecond}
	tr, _, _ := tracker(t, p, fakeThreads{}, nil)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if _, err := tr.Refresh(context.Background()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if p.asks != 1 || p.most != 1 {
		t.Errorf("asked %d times, %d at once; want one, the others taking its answer", p.asks, p.most)
	}
}

func TestTheWindowsComeByGroup(t *testing.T) {
	t.Parallel()
	first := agent.Window{Group: "A models", Name: "five_hour", Label: "Session", Left: 1}
	second := agent.Window{Group: "A models", Name: "seven_day", Label: "Weekly", Left: 2}
	third := agent.Window{Group: "B models", Name: "five_hour", Label: "Session", Left: 3}
	tr, _, _ := tracker(t, silent{&plan{windows: []agent.Window{third, second, first}}}, fakeThreads{}, nil)
	if got, _ := tr.Refresh(t.Context()); !reflect.DeepEqual(got.Windows, []agent.Window{first, second, third}) {
		t.Errorf("windows = %+v, want each group's together, the session first", got.Windows)
	}
}
