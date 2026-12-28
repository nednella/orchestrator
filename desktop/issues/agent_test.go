package issues_test

import (
	"slices"
	"testing"

	"github.com/nednella/orchestrator/desktop/internal/apptest"
)

const agentQueue = `    queue_sections:
      - name: Ready
        labels: [ready]
        actions:
          - {name: Work, command: "/work {n}"}
          - {name: Opus, command: "/work {n}", model: opus}
`

func TestIssueThreadsGetTheModelTheirLabelsAndActionPick(t *testing.T) {
	t.Parallel()
	h := apptest.NewWith(t, apptest.Options{Queue: agentQueue})
	h.GH.SetIssues(`[
		{"number":7,"title":"No labels","url":"https://x/7","labels":[{"name":"ready"}]},
		{"number":9,"title":"An old agent label","url":"https://x/9","labels":[{"name":"ready"},{"name":"agent:codex"}]},
		{"number":10,"title":"Model claude takes","url":"https://x/10","labels":[{"name":"ready"},{"name":"model:sonnet"}]},
		{"number":11,"title":"Model claude refuses","url":"https://x/11","labels":[{"name":"ready"},{"name":"model:other-model"}]},
		{"number":12,"title":"Model claude refuses, under another action","url":"https://x/12","labels":[{"name":"ready"},{"name":"model:other-model"}]}
	]`)

	tests := []struct {
		name   string
		issue  int
		action string
		model  string
	}{
		{"no labels", 7, "", ""},
		{"an old agent label is ignored", 9, "", ""},
		{"a model label claude takes", 10, "", "sonnet"},
		{"a model label claude refuses is skipped", 11, "", ""},
		{"another action's model", 12, "Opus", "opus"},
	}
	for _, tt := range tests {
		s, err := h.StartIssueWith(tt.issue, tt.action)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		if s.Model != tt.model || s.Effort != "" {
			t.Errorf("%s: thread runs %s %s, want %s", tt.name, s.Model, s.Effort, tt.model)
		}
		if model, effort := flagsOf(t, h.ClaudeDir(), s.ID); model != tt.model || effort != "" {
			t.Errorf("%s: claude got --model %q --effort %q, want %q and none", tt.name, model, effort, tt.model)
		}
		if err := h.SettleThread(s.ID); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLabelsAndActionsTakeAntigravitysModels(t *testing.T) {
	t.Parallel()
	h := apptest.NewWith(t, apptest.Options{Queue: `    queue_sections:
      - name: Ready
        labels: [ready]
        actions:
          - {name: Work, command: "Fix {n}", model: agy/gemini-4-neon, effort: low}
          - {name: Wrong, command: "Fix {n}", model: agy/gemini-4-neon, effort: max}
`})
	if _, err := h.Models("agy"); err != nil {
		t.Fatal(err)
	}
	h.GH.SetIssues(`[
		{"number":7,"title":"The action's","url":"https://x/7","labels":[{"name":"ready"}]},
		{"number":8,"title":"The labels'","url":"https://x/8","labels":[{"name":"ready"},{"name":"effort:high"}]},
		{"number":9,"title":"Wrong labels","url":"https://x/9","labels":[{"name":"ready"},{"name":"model:agy/gone"},{"name":"effort:medium"}]}
	]`)
	list, err := h.Issues(true)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{`model:agy/gone is ignored: Antigravity has no model "agy/gone"`, `effort:medium is ignored: agy/gemini-4-neon takes an effort of low, high, not "medium"`}
	for _, is := range list {
		if is.Number == 9 && !slices.Equal(is.Ignored, want) || is.Number != 9 && len(is.Ignored) > 0 {
			t.Errorf("#%d ignored = %q", is.Number, is.Ignored)
		}
	}
	if _, err := h.StartIssueWith(9, "Wrong"); err == nil || err.Error() != `The action Wrong cannot start: agy/gemini-4-neon takes an effort of low, high, not "max"` {
		t.Errorf("an action with a wrong effort: %v", err)
	}
	for number, effort := range map[int]string{7: "low", 8: "high"} {
		got, err := h.StartIssue(number)
		if err != nil || got.Provider != "agy" || got.Model != "agy/gemini-4-neon" || got.Effort != effort {
			t.Errorf("#%d started %+v, %v, want agy at %s", number, got, err, effort)
		}
		// The thread keeps its own model, so an action that could start none still opens it.
		for _, state := range []string{"live", "settled"} {
			if again, err := h.StartIssueWith(number, "Wrong"); err != nil || again.ID != got.ID {
				t.Errorf("#%d's %s thread under an action with a wrong effort = %+v, %v", number, state, again, err)
			}
			if err := h.SettleThread(got.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestTheQueueSaysWhichLabelsClaudeIgnores(t *testing.T) {
	t.Parallel()
	h := apptest.NewWith(t, apptest.Options{Queue: agentQueue})
	h.GH.SetIssues(`[
		{"number":7,"title":"Labels claude takes","url":"https://x/7","labels":[{"name":"ready"},{"name":"model:opus"},{"name":"effort:medium"}]},
		{"number":8,"title":"Labels claude refuses","url":"https://x/8","labels":[{"name":"ready"},{"name":"model:other-model"},{"name":"effort:hgih"}]}
	]`)
	list, err := h.Issues(true)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int][]string{
		7: {},
		8: {`model:other-model is ignored: claude has no model "other-model"`, `effort:hgih is ignored: claude takes an effort of low, medium, high, xhigh, max, ultracode, not "hgih"`},
	}
	for _, is := range list {
		if !slices.Equal(is.Ignored, want[is.Number]) || is.Ignored == nil {
			t.Errorf("#%d ignored = %q, want %q", is.Number, is.Ignored, want[is.Number])
		}
	}
}
