package codex

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/chat"
)

// asked is a Provider that finds the fake codex with vars set, and a function that gives the methods it has got.
func asked(t *testing.T, vars ...string) (Provider, func() []string) {
	t.Helper()
	dir := t.TempDir()
	record := filepath.Join(dir, "record.jsonl")
	script := fmt.Sprintf("#!/bin/sh\n[ \"$*\" = app-server ] || exit 9\nexec '%s' '-test.run=^TestHelperFakeCodex$'\n", os.Args[0])
	if err := os.WriteFile(filepath.Join(dir, "codex"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	env := append([]string{"PATH=" + dir + ":/usr/bin:/bin", "CODEX_HOME=" + dir, "FAKE_CODEX_RECORD=" + record}, vars...)
	return New(env), func() (methods []string) {
		data, _ := os.ReadFile(record)
		for line := range strings.Lines(string(data)) {
			var m struct{ Method string }
			if err := json.Unmarshal([]byte(line), &m); err != nil {
				t.Fatal(err)
			}
			methods = append(methods, m.Method)
		}
		return methods
	}
}

func modelsOf(ids ...string) string {
	var list []string
	for _, id := range ids {
		list = append(list, fmt.Sprintf(`{"model":%q,"displayName":%q}`, id, strings.ToUpper(id)))
	}
	return strings.Join(list, ",")
}

func TestTheModelsOfTheAccount(t *testing.T) {
	t.Parallel()
	p, methods := asked(t)
	if err := p.ValidModel("codex/unheard-of", "high"); err != nil {
		t.Errorf("a model before codex listed any: %v", err)
	}
	low, medium, high := agent.Effort{ID: "low", Label: "Low"}, agent.Effort{ID: "medium", Label: "Medium"}, agent.Effort{ID: "high", Label: "High"}
	want := []agent.Model{
		{ID: "codex/gpt-6-luna", Name: "GPT-6-Luna", Short: "GPT-6-Luna", Full: "codex/gpt-6-luna", Default: "medium", Efforts: []agent.Effort{low, medium, high, {ID: "xhigh", Label: "Extra High"}, {ID: "max", Label: "Max"}}},
		{ID: "codex/gpt-5.6-luna", Name: "GPT-5.6-Luna", Short: "GPT-5.6-Luna", Full: "codex/gpt-5.6-luna", Default: "low", Efforts: []agent.Effort{low, medium, high}},
	}
	for range 2 {
		if got, err := p.Models(t.Context()); err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("Models =\n%+v, %v, want\n%+v", got, err, want)
		}
	}
	// The list needs no thread, so it uses nothing of the plan.
	if got := methods(); !slices.Equal(got, []string{"initialize", "initialized", "account/read", "model/list"}) {
		t.Errorf("codex got %q", got)
	}
	if err := p.ValidModel("codex/gpt-6-luna", "xhigh"); err != nil {
		t.Error(err)
	}
	for _, m := range [][2]string{{"codex/gpt-6-review", ""}, {"codex/gpt-6-luna", "persistent"}, {"codex/gpt-5.6-luna", "max"}} {
		if p.ValidModel(m[0], m[1]) == nil {
			t.Errorf("%s at %q passes, which the menu does not offer", m[0], m[1])
		}
	}
}

func TestTheModelsComeInPages(t *testing.T) {
	t.Parallel()
	p, _ := asked(t, `FAKE_CODEX_MODELS={"":{"data":[`+modelsOf("a", "b")+`],"nextCursor":"2"},"2":{"data":[`+modelsOf("c")+`,{"model":"d","displayName":"D","isDefault":true}],"nextCursor":null}}`)
	models, err := p.Models(t.Context())
	var ids []string
	for _, m := range models {
		ids = append(ids, m.ID)
	}
	if err != nil || !slices.Equal(ids, []string{"codex/d", "codex/a", "codex/b", "codex/c"}) {
		t.Errorf("Models = %q, %v, want the default first and then codex's order", ids, err)
	}
}

func TestModelsThatCodexCannotGive(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, env, want string
		forOwner        bool
	}{
		{"an old codex", "FAKE_CODEX_VERSION=0.179.2", "Codex 0.179.2 is too old for orchestrator: run `codex update` in a terminal", true},
		{"signed out", `FAKE_CODEX_ACCOUNT={"account":null,"requiresOpenaiAuth":true}`, errSignedOut.Error(), true},
		{"an API key", `FAKE_CODEX_ACCOUNT={"account":{"type":"apiKey"},"requiresOpenaiAuth":true}`, errAPIKey.Error(), true},
		{"a refusal", `FAKE_CODEX_REFUSES=model/list {"code":-32603,"message":"no network"}`, "codex model/list: no network", false},
		{"no models", `FAKE_CODEX_MODELS={"":{"data":[],"nextCursor":null}}`, "codex model/list gives none", false},
		{"an end before the answer", "CODEX_HOME=", "Codex ended before it answered: fake codex: CODEX_HOME is not set", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, _ := asked(t, tt.env)
			models, err := p.Models(t.Context())
			var notReady *agent.NotReady
			if models != nil || err == nil || err.Error() != tt.want || errors.As(err, &notReady) != tt.forOwner {
				t.Errorf("Models = %v, %v, want the error %q, for the owner: %v", models, err, tt.want, tt.forOwner)
			}
		})
	}
	if _, err := New([]string{"PATH=" + t.TempDir()}).Models(t.Context()); err != errNotInstalled {
		t.Errorf("with no codex: %v", err)
	}
}

func TestACodexThatDoesNotAnswerIsStopped(t *testing.T) {
	t.Parallel()
	p, _ := asked(t, "FAKE_CODEX_SILENT=1")
	if err := p.ask(t.Context(), 2*time.Second, nil); err == nil || err.Error() != "Codex did not answer in time" {
		t.Errorf("err = %v", err)
	}
}

func TestAReadLeavesNothingRunning(t *testing.T) {
	good, _ := asked(t)
	silent, _ := asked(t, "FAKE_CODEX_SILENT=1")
	before := runtime.NumGoroutine()
	for range 3 {
		if _, err := good.listModels(); err != nil {
			t.Fatal(err)
		}
		if _, err := good.Limits(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
		if err := silent.ask(t.Context(), 100*time.Millisecond, nil); err == nil {
			t.Fatal("a codex that says nothing answered")
		}
	}
	after := runtime.NumGoroutine()
	for deadline := time.Now().Add(5 * time.Second); after > before && time.Now().Before(deadline); after = runtime.NumGoroutine() {
		time.Sleep(10 * time.Millisecond)
	}
	if after > before {
		t.Errorf("9 reads leave %d goroutines", after-before)
	}
}

func TestAThreadRunsAtTheLevelOfItsModel(t *testing.T) {
	t.Parallel()
	p, _ := asked(t)
	of := func(model, effort string) string {
		return p.Fill("", agent.Launch{Model: model, Effort: effort}).Effort
	}
	if got := of("codex/gpt-6-luna", ""); got != "" {
		t.Errorf("the level before codex listed its models = %q", got)
	}
	if _, err := p.Models(t.Context()); err != nil {
		t.Fatal(err)
	}
	if luna, older, picked := of("codex/gpt-6-luna", ""), of("codex/gpt-5.6-luna", ""), of("codex/gpt-6-luna", "low"); luna != "medium" || older != "low" || picked != "low" {
		t.Errorf("the levels are %q, %q and %q", luna, older, picked)
	}
	// A thread can start before the app has the list.
	for model, want := range map[string]string{"codex/gpt-5.6-luna": "low", "codex/unheard-of": "medium"} {
		r := start(t, agent.Launch{Model: model}, nil)
		if _, init := r.untilKind(chat.KindInit); init.Effort != want {
			t.Errorf("%s runs at %q, want %q", model, init.Effort, want)
		}
		if config := paramsOf(t, r.wrote("thread/start")[0])["config"].(map[string]any); config["model_reasoning_effort"] != want {
			t.Errorf("%s opens at %v, want %q", model, config["model_reasoning_effort"], want)
		}
	}
}
