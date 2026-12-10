package orchestration_test

import (
	"testing"

	"github.com/nednella/orchestrator/desktop/internal/apptest"
	"github.com/nednella/orchestrator/internal/thread"
)

func TestOrchestratorDelegatesAndSendsUpToItsGrant(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	o, err := h.NewOrchestrator("Ship the importer", "supervised", "n")
	if err != nil {
		t.Fatal(err)
	}
	if permissionMode(t, h, o.ID) != "plan" {
		t.Fatalf("the orchestrator runs in %s mode", permissionMode(t, h, o.ID))
	}

	c := mustDelegate(t, h, o.ID, `{"task":"build it"}`)
	if c.Access != string(thread.Supervised) || c.Where != "worktree" {
		t.Errorf("the orchestrator's child: %+v; want supervised in a worktree", c)
	}
	if r := row(t, h, c.ID); r.Grant != "" || r.Parent != o.ID {
		t.Errorf("the child's row: grant %q, parent %q", r.Grant, r.Parent)
	}
	if a := sendAs(t, h, o.ID, `{"thread":"`+c.ID+`","text":"also the tests"}`); a.ID == "" && !a.Held {
		t.Errorf("send answered %+v", a)
	}
	if _, err := delegateAs(t, h, o.ID, `{"task":"do it","access":"full"}`); err != "A thread with supervised access cannot start a child with full access" {
		t.Errorf("a Full child: %q", err)
	}
}
