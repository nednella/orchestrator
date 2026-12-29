package orchestration_test

import (
	"strings"
	"testing"

	"github.com/nednella/orchestrator/desktop/internal/apptest"
)

func TestACodexChildWorksForACodexThread(t *testing.T) {
	t.Parallel()
	const luna = "codex/gpt-6-luna"
	h := apptest.New(t)
	started, err := h.NewThread("work", "Plan the release", luna, "low", "supervised")
	if err != nil {
		t.Fatal(err)
	}
	parent := started.ID
	apptest.Eventually(t, "the parent's reply", func() bool { return row(t, h, parent).State == "idle" })
	c := mustDelegate(t, h, parent, `{"task":"Count the files","title":"Count files","access":"read","model":"`+luna+`","effort":"high"}`).ID
	if got := row(t, h, c); got.Provider != "codex" || got.Model != luna || got.Effort != "high" {
		t.Errorf("the child = %+v", got)
	}
	apptest.Eventually(t, "the child's result", func() bool { return len(results(t, h, parent, c)) == 1 })
	if body := results(t, h, parent, c)[0].Body; !strings.HasPrefix(body, "You said: ") || !strings.HasSuffix(body, "Count the files") {
		t.Errorf("the result = %q", body)
	}
	quiet(t, h, c)
	if sent := sendAs(t, h, parent, `{"thread":"`+c+`","text":"Count them again"}`); !sent.Woke {
		t.Errorf("send = %+v, want the child woken", sent)
	}
	apptest.Eventually(t, "the later result", func() bool { return len(results(t, h, parent, c)) == 2 })
	if resumed := h.AgentRequests(t, c, "thread/resume"); len(resumed) != 1 {
		t.Errorf("the child's codex resumed %d times, want once", len(resumed))
	}
	if err := useTool(t, h, parent, "new_thread", `{"title":"Count","prompt":"Count the files","model":"`+luna+`","effort":"low"}`, nil); err != "" {
		t.Fatal(err)
	}
	if got, _ := threadTitled(h, "Count"); got.Provider != "codex" || got.Model != luna || got.Effort != "low" {
		t.Errorf("the new thread = %+v", got)
	}
}
