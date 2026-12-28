package orchestration_test

import (
	"strings"
	"testing"
	"time"

	"github.com/nednella/orchestrator/desktop/internal/apptest"
)

const neon = "agy/gemini-4-neon"

// agyRead says whether a message that the thread's stand-in agy got holds every one of parts.
func agyRead(t *testing.T, h *apptest.Harness, id string, parts ...string) bool {
	t.Helper()
	for _, r := range h.AgyRequests(t, id, "session/prompt") {
		all := true
		for _, part := range parts {
			all = all && strings.Contains(string(r.Params), part)
		}
		if all {
			return true
		}
	}
	return false
}

func TestAnAntigravityChildWorksForAClaudeThread(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	parent := newThread(t, h, "Plan the release").ID
	c := mustDelegate(t, h, parent, `{"task":"Count the files","title":"Count files","access":"read","model":"`+neon+`","effort":"low"}`).ID
	if got := row(t, h, c); got.Provider != "agy" || got.Model != neon || got.Effort != "low" {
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
	if body := results(t, h, parent, c)[1].Body; !strings.HasSuffix(body, "Count them again") {
		t.Errorf("the later result = %q", body)
	}
	if resumed := h.AgyRequests(t, c, "session/resume"); len(resumed) != 1 {
		t.Errorf("the child's agy resumed %d times, want once", len(resumed))
	}
}

func TestAClaudeChildWorksForAnAntigravityThread(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s, err := h.NewThreadOn(neon, "Plan the release")
	if err != nil {
		t.Fatal(err)
	}
	apptest.Eventually(t, "the parent's first turn", func() bool { return turnEnded(t, h, s.ID) })
	c := mustDelegate(t, h, s.ID, `{"task":"Count the files","title":"Count files","access":"read"}`).ID
	if got := row(t, h, c); got.Provider != "claude" || got.Parent != s.ID {
		t.Errorf("the child = %+v", got)
	}
	apptest.Eventually(t, "the result in a message of the parent's", func() bool {
		return agyRead(t, h, s.ID, "APPLICATION_PROMPT: Task Count files in thread "+c+" completed:", "done")
	})
	quiet(t, h, c)
}

func TestAChildWhoseAntigravityDoesNotStartFailsForItsParent(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	parent := newThread(t, h, "Plan the release").ID
	const why = "Antigravity 1.5.25 is too old for orchestrator: run `agy update` in a terminal"
	h.AgyAs(t, map[string]string{"FAKE_AGY_VERSION": "1.5.25", "FAKE_AGY_DELAY": "2s"})
	task := `{"task":"Count the files","title":"Count files","access":"read","model":"` + neon + `"}`

	told := mustDelegate(t, h, parent, task).ID
	apptest.Eventually(t, "the failure in a message of the parent's", func() bool { return len(results(t, h, parent, told)) == 1 })
	if text := results(t, h, parent, told)[0].Text; !strings.Contains(text, "failed: "+why) {
		t.Errorf("the result = %q", text)
	}
	apptest.Eventually(t, "the child asleep", func() bool { return asleep(t, h, told) })

	waited := mustDelegate(t, h, parent, task).ID
	r := waitResultOf(t, waitInBackground(t, h, parent, waited, 20*time.Second), 25*time.Second)
	if want := "Thread " + waited + "'s turn failed: " + why; !r.a.Done || r.a.Text != want {
		t.Errorf("wait answered %+v, want %q", r, want)
	}
	time.Sleep(500 * time.Millisecond)
	if got := results(t, h, parent, waited); len(got) != 0 {
		t.Errorf("the failure came as a message too: %+v", got)
	}
}
