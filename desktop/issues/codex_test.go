package issues_test

import (
	"strings"
	"testing"

	"github.com/nednella/orchestrator/desktop/internal/apptest"
)

func TestAnIssueRunsOnCodexByItsActionOrItsLabel(t *testing.T) {
	t.Parallel()
	h := apptest.NewWith(t, apptest.Options{Queue: strings.Replace(agyQueue, "agy/gemini-4-neon", "codex/gpt-6-luna", 1)})
	h.GH.SetIssues(`[
		{"number":7,"title":"No labels","url":"https://x/7","labels":[{"name":"ready"}]},
		{"number":8,"title":"A label","url":"https://x/8","labels":[{"name":"ready"},{"name":"model:codex/gpt-6-luna"},{"name":"effort:low"}]}
	]`)
	for _, tt := range []struct {
		issue                   int
		action, effort, command string
	}{
		{7, "Neon", "high", "/ship 7"},
		{8, "", "low", "/ship 8"},
	} {
		s, err := h.StartIssueWith(tt.issue, tt.action)
		if err != nil {
			t.Fatalf("#%d: %v", tt.issue, err)
		}
		if s.Provider != "codex" || s.Model != "codex/gpt-6-luna" || s.Effort != tt.effort {
			t.Errorf("#%d runs on %s, %s, %s", tt.issue, s.Provider, s.Model, s.Effort)
		}
		eventually(t, "the action's command", func() bool {
			turns := h.AgentRequests(t, s.ID, "turn/start")
			return len(turns) == 1 && strings.Contains(string(turns[0].Params), tt.command) && strings.Contains(string(turns[0].Params), `"effort":"`+tt.effort+`"`)
		})
	}
}
