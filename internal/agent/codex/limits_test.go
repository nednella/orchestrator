package codex

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/codex/codextest"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/host"
)

func TestReadUsage(t *testing.T) {
	const older = `"rateLimits":{"limitId":"codex","primary":{"usedPercent":9,"windowDurationMins":300}}`
	for _, tt := range []struct {
		name, answer string
		want         []agent.Window
	}{
		{"a window of 30 days", codextest.Limits, []agent.Window{{Name: "minutes:43200", Label: "30 days", Left: 75, ResetsAt: 4102444800000}}},
		{"two windows", `{` + older + `,"rateLimitsByLimitId":{"codex":{"limitId":"codex","primary":{"usedPercent":12.5,"windowDurationMins":300,"resetsAt":10},"secondary":{"usedPercent":101,"windowDurationMins":10080}}}}`,
			[]agent.Window{{Name: "five_hour", Label: "Session", Left: 87.5, ResetsAt: 10000}, {Name: "seven_day", Label: "Weekly"}}},
		{"a model with a limit of its own", `{` + older + `,"rateLimitsByLimitId":{"codex_astra":{"limitId":"codex_astra","limitName":"GPT-6.3-Astra","primary":{"usedPercent":0,"windowDurationMins":1440}},"codex_other":{"limitId":"codex_other","primary":{"usedPercent":0,"windowDurationMins":60}}}}`,
			[]agent.Window{{Group: "GPT-6.3-Astra", Name: "minutes:1440", Label: "1 day", Left: 100}, {Group: "codex_other", Name: "minutes:60", Label: "1 hour", Left: 100}}},
		{"other lengths", `{"rateLimits":{"primary":{"usedPercent":0,"windowDurationMins":90},"secondary":{"usedPercent":0,"windowDurationMins":null}},"rateLimitsByLimitId":null}`,
			[]agent.Window{{Name: "minutes:90", Label: "90 minutes", Left: 100}, {Name: "limit", Label: "Limit", Left: 100}}},
		{"no windows", `{"rateLimits":{"limitId":"codex","primary":null,"secondary":null},"rateLimitsByLimitId":{"codex":{"limitId":"codex","primary":null,"secondary":null}}}`, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got, err := (Provider{}).ReadUsage(json.RawMessage(tt.answer)); err != nil || !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ReadUsage = %+v, %v; want %+v", got, err, tt.want)
			}
		})
	}
	if _, err := (Provider{}).ReadUsage(json.RawMessage(`[]`)); err == nil {
		t.Error("an answer of another shape passes")
	}
}

func TestReadRateLimit(t *testing.T) {
	for _, tt := range []struct {
		name, info string
		want       []agent.Window
	}{
		{"the plan's own", `{"rateLimits":{"limitId":"codex","primary":{"usedPercent":1,"windowDurationMins":43200}}}`, []agent.Window{{Name: "minutes:43200", Label: "30 days", Left: 99}}},
		{"another one by its name", `{"rateLimits":{"limitId":"x","limitName":"X","primary":{"usedPercent":1,"windowDurationMins":300}}}`, []agent.Window{{Group: "X", Name: "five_hour", Label: "Session", Left: 99}}},
		{"another one with no name", `{"rateLimits":{"limitId":"x","primary":{"usedPercent":1,"windowDurationMins":300}}}`, nil},
		{"another shape", `[]`, nil},
	} {
		if got := (Provider{}).ReadRateLimit(json.RawMessage(tt.info)); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: %+v, want %+v", tt.name, got, tt.want)
		}
	}
}

func TestLimitsWithNoThread(t *testing.T) {
	t.Parallel()
	p, methods := asked(t)
	got, err := p.Limits(t.Context(), "")
	if want := []agent.Window{{Name: "minutes:43200", Label: "30 days", Left: 75, ResetsAt: 4102444800000}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Limits = %+v, %v", got, err)
	}
	if got := methods(); !slices.Equal(got, []string{"initialize", "initialized", "account/read", "account/rateLimits/read"}) {
		t.Errorf("codex got %q", got)
	}
	out, _ := asked(t, `FAKE_CODEX_ACCOUNT={"account":null,"requiresOpenaiAuth":true}`)
	if _, err := out.Limits(t.Context(), ""); err != errSignedOut {
		t.Errorf("signed out: %v", err)
	}
}

func TestAThreadTellsTheLimits(t *testing.T) {
	t.Parallel()
	const update = `{"rateLimits":{"limitId":"codex","primary":{"usedPercent":2,"windowDurationMins":43200}}}`
	r := start(t, agent.Launch{}, script(begins(1), `{"dir":"in","msg":{"method":"account/rateLimits/updated","params":`+update+`}}`, ends(1, "completed")), env("FAKE_CODEX_GATED=1"))
	early, stop := context.WithTimeout(r.ctx(), 200*time.Millisecond)
	defer stop()
	if raw, err := host.Usage(early, r.socket); err == nil {
		t.Errorf("before the thread is open codex tells %s", raw)
	}
	answers := make(chan []agent.Window, 1)
	go func() {
		raw, err := host.Usage(r.ctx(), r.socket)
		if err != nil {
			t.Errorf("Usage: %v", err)
		}
		windows, _ := Provider{}.ReadUsage(raw)
		answers <- windows
	}()
	r.open()
	if got := <-answers; len(got) != 1 || got[0].Label != "30 days" {
		t.Errorf("the thread tells %+v", got)
	}
	if first := r.wrote("thread/start", "account/rateLimits/read")[0]; !strings.Contains(first, "thread/start") {
		t.Errorf("codex is asked before its thread is open: %s", first)
	}
	r.send("go")
	if _, e := r.untilKind(chat.KindRateLimit); string(e.Input) != update {
		t.Errorf("the update = %s", e.Input)
	}
}
