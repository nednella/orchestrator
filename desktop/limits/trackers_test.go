package limits

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agents"
	"github.com/nednella/orchestrator/internal/chat"
)

// second is an agent beside Claude whose threads tell nothing of the limits. Its command is one every Mac has.
type second struct {
	silent
	command string
}

func (s second) Name() string                  { return "second" }
func (s second) Label() string                 { return "Second" }
func (s second) Command(agent.Launch) []string { return []string{s.command} }

func TestEachAgentHasLimitsOfItsOwn(t *testing.T) {
	t.Parallel()
	seconds := []agent.Window{{Group: "Fast models", Name: "five_hour", Label: "Session", Left: 50}}
	event := chat.Event{Kind: chat.KindRateLimit, Input: json.RawMessage(`{"rateLimitType":"five_hour","utilization":0.4}`)}
	session := agent.Window{Name: "five_hour", Label: "Session", Left: 60}
	for _, tt := range []struct {
		name, command string
		want          map[string][]agent.Window
		asks          int
	}{
		{"both installed", "sh", map[string][]agent.Window{"claude": {session, weekly[0]}, "second": seconds}, 1},
		{"the second not installed", "no-such-agent", map[string][]agent.Window{"claude": {session, weekly[0]}}, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := &plan{windows: seconds}
			registry := agents.Registry{Providers: []agent.Provider{&plan{windows: weekly}, second{silent{p}, tt.command}}, Env: []string{"PATH=/bin"}}
			trackers := New(registry, fakeThreads{}, nil, t.TempDir(), func(string, any) {})
			if _, err := trackers.Refresh(t.Context()); err != nil {
				t.Fatal(err)
			}
			trackers.Seen("second", event)
			trackers.Seen("unknown", event)
			trackers.Seen("", event) // a run whose start names no agent is Claude's
			got := map[string][]agent.Window{}
			for _, l := range trackers.Limits() {
				got[l.Provider] = l.Windows
			}
			if !reflect.DeepEqual(got, tt.want) || p.asked() != tt.asks {
				t.Errorf("limits = %+v after asking the second agent %d times, want %+v and %d", got, p.asked(), tt.want, tt.asks)
			}
		})
	}
}

func TestRefreshGivesWhatATurnToldMeanwhile(t *testing.T) {
	t.Parallel()
	first := make(chan struct{}, 1)
	slow := &plan{windows: weekly, delay: 200 * time.Millisecond}
	registry := agents.Registry{Providers: []agent.Provider{&plan{windows: weekly}, second{silent{slow}, "sh"}}, Env: []string{"PATH=/bin"}}
	trackers := New(registry, fakeThreads{}, nil, t.TempDir(), func(_ string, payload any) {
		if payload.(Limits).Provider == "claude" {
			select {
			case first <- struct{}{}:
			default:
			}
		}
	})
	go func() {
		<-first
		trackers.Seen("claude", chat.Event{Kind: chat.KindRateLimit, Input: json.RawMessage(`{"rateLimitType":"seven_day","utilization":0.5}`)})
	}()
	got, err := trackers.Refresh(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if want := []agent.Window{{Name: "seven_day", Label: "Weekly", Left: 50}}; !reflect.DeepEqual(got[0].Windows, want) {
		t.Errorf("windows = %+v, want what the turn told while the other agent answered, %+v", got[0].Windows, want)
	}
}
