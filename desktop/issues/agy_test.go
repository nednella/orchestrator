package issues_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/nednella/orchestrator/desktop/internal/apptest"
	ctl "github.com/nednella/orchestrator/internal/control"
	"github.com/nednella/orchestrator/internal/prompts"
)

const agyQueue = `    queue_sections:
      - name: Ready
        labels: [ready]
        actions:
          - {name: Work, command: "/ship {n}"}
          - {name: Neon, command: "/ship {n}", model: agy/gemini-4-neon, effort: high}
`

// agyPrompts are the texts of the messages the thread's stand-in agy got.
func agyPrompts(t *testing.T, h *apptest.Harness, id string) (prompts []string) {
	t.Helper()
	for _, r := range h.AgentRequests(t, id, "session/prompt") {
		prompts = append(prompts, string(r.Params))
	}
	return prompts
}

func TestAnIssueRunsOnAntigravityByItsActionOrItsLabel(t *testing.T) {
	t.Parallel()
	h := apptest.NewWith(t, apptest.Options{Queue: agyQueue})
	h.GH.SetIssues(`[
		{"number":7,"title":"No labels","url":"https://x/7","labels":[{"name":"ready"}]},
		{"number":8,"title":"A label","url":"https://x/8","labels":[{"name":"ready"},{"name":"model:agy/gemini-4-neon"},{"name":"effort:low"}]}
	]`)
	for _, tt := range []struct {
		issue           int
		action, effort  string
		command, option string
	}{
		{7, "Neon", "high", "/ship 7", `"value":"high"`},
		{8, "", "low", "/ship 8", `"value":"low"`},
	} {
		s, err := h.StartIssueWith(tt.issue, tt.action)
		if err != nil {
			t.Fatalf("#%d: %v", tt.issue, err)
		}
		if s.Provider != "agy" || s.Model != "agy/gemini-4-neon" || s.Effort != tt.effort {
			t.Errorf("#%d runs on %s, %s, %s", tt.issue, s.Provider, s.Model, s.Effort)
		}
		eventually(t, "the action's command", func() bool {
			got := agyPrompts(t, h, s.ID)
			return len(got) == 1 && strings.Contains(got[0], tt.command)
		})
		options := h.AgentRequests(t, s.ID, "session/set_config_option")
		if len(options) == 0 || !strings.Contains(string(options[len(options)-1].Params), tt.option) {
			t.Errorf("#%d: agy's options = %+v, want %s last", tt.issue, options, tt.option)
		}
	}
}

// A conversation of agy's keeps the system prompt it began with, so a new handover comes with the command.
func TestAnIssueOnAntigravityGetsTheNewHandoverAtItsWake(t *testing.T) {
	t.Parallel()
	h := apptest.NewWith(t, apptest.Options{Queue: strings.Replace(agyQueue, `command: "/ship {n}"}`, `command: "/ship {n}", model: agy/gemini-4-neon}`, 1)})
	h.GH.SetIssues(`[{"number":7,"title":"No labels","url":"https://x/7","labels":[{"name":"ready"}]}]`)
	if resp := h.AskTool(t, ctl.Request{Cmd: "issue", Args: []string{"7"}, Opts: map[string]string{"prompt": "the patch is in /tmp/x"}}); !resp.OK {
		t.Fatalf("issue 7 = %+v", resp)
	}
	s := h.Threads().List()[0]
	eventually(t, "agy's session", func() bool { return len(h.AgentRequests(t, s.ID, "session/new")) == 1 })
	if opened := h.AgentRequests(t, s.ID, "session/new"); !strings.Contains(string(opened[0].Params), "the patch is in /tmp/x") {
		t.Errorf("session/new = %+v, want the handover in its system prompt", opened)
	}
	eventually(t, "the first command", func() bool { got, _ := h.Thread(s.ID); return len(agyPrompts(t, h, s.ID)) == 1 && got.State == "idle" })
	if err := h.SettleThread(s.ID); err != nil {
		t.Fatal(err)
	}
	if resp := h.AskTool(t, ctl.Request{Cmd: "issue", Args: []string{"7"}, Opts: map[string]string{"prompt": "now see /tmp/y"}}); !resp.OK {
		t.Fatalf("issue 7 again = %+v", resp)
	}
	eventually(t, "the second command", func() bool { return len(agyPrompts(t, h, s.ID)) == 2 })
	again := agyPrompts(t, h, s.ID)[1]
	if !strings.Contains(again, strings.SplitN(prompts.Handover("now see /tmp/y"), "\n", 2)[0]) || !strings.Contains(again, "now see /tmp/y") || !strings.Contains(again, "/ship 7") {
		t.Errorf("the second message = %s, want the new handover and the command", again)
	}
}

func TestTheQueueSaysWhichLabelsAntigravityIgnores(t *testing.T) {
	t.Parallel()
	h := apptest.NewWith(t, apptest.Options{Queue: agyQueue})
	h.GH.SetIssues(`[
		{"number":7,"title":"A model agy has","url":"https://x/7","labels":[{"name":"ready"},{"name":"model:agy/gemini-4-neon"}]},
		{"number":8,"title":"A model agy does not have","url":"https://x/8","labels":[{"name":"ready"},{"name":"model:agy/unheard-of"}]}
	]`)
	if _, err := h.Models("agy"); err != nil {
		t.Fatal(err)
	}
	list, err := h.Issues(true)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int][]string{7: {}, 8: {`model:agy/unheard-of is ignored: Antigravity has no model "agy/unheard-of"`}}
	for _, is := range list {
		if !slices.Equal(is.Ignored, want[is.Number]) {
			t.Errorf("#%d ignored = %q, want %q", is.Number, is.Ignored, want[is.Number])
		}
	}
}
