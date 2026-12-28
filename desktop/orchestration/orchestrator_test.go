package orchestration_test

import (
	"strings"
	"testing"

	"github.com/nednella/orchestrator/desktop/internal/apptest"
	"github.com/nednella/orchestrator/internal/prompts"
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

func TestNewThreadToolStartsAnOrchestrator(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	lead, err := h.NewOrchestrator("Plan the release", "supervised", "n")
	if err != nil {
		t.Fatal(err)
	}
	supervised := threadWith(t, h, "supervised", thread.Supervised).ID
	full := threadWith(t, h, "full", thread.Full).ID
	read := threadWith(t, h, "read", thread.Read).ID
	const noGrant = "An orchestrator's children get Supervised or Full access"
	tests := []struct {
		name, caller, asked string
		grant               thread.Access
		err                 string
	}{
		{"supervised by default", supervised, "", thread.Supervised, ""},
		{"full asks supervised", full, "supervised", thread.Supervised, ""},
		{"full by default", full, "", thread.Full, ""},
		{"an orchestrator gives its own grant", lead.ID, "", thread.Supervised, ""},
		{"supervised asks full", supervised, "full", "", "A thread with supervised access cannot start a thread with full access"},
		{"an orchestrator asks above its grant", lead.ID, "full", "", "A thread with supervised access cannot start a thread with full access"},
		{"read by default", read, "", "", noGrant},
		{"read asks supervised", read, "supervised", "", "A thread with read access cannot start a thread with supervised access"},
		{"a read grant", full, "read", "", noGrant},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := `{"title":"` + tt.name + `","prompt":"ship the importer","orchestrator":true`
			if tt.asked != "" {
				input += `,"access":"` + tt.asked + `"`
			}
			err := useTool(t, h, tt.caller, "new_thread", input+"}", nil)
			got, started := threadTitled(h, tt.name)
			if tt.err != "" {
				if err != tt.err || started {
					t.Errorf("new_thread = %q, started %v; want %q and no thread", err, started, tt.err)
				}
				return
			}
			if err != "" || !started {
				t.Fatalf("new_thread = %q, started %v", err, started)
			}
			if got.Access != thread.Read || got.Grant != tt.grant || got.Parent != "" || got.Pin != "" {
				t.Errorf("orchestrator = %+v; want a Read one with a %s grant, no parent and no pin", got, tt.grant)
			}
			if mode := permissionMode(t, h, got.ID); mode != "plan" {
				t.Errorf("the orchestrator runs in %s mode", mode)
			}
			if prompt := systemPrompt(t, h, got.ID); !strings.Contains(prompt, prompts.Orchestrator(string(tt.grant), "AskUserQuestion")) {
				t.Errorf("system prompt = %s", prompt)
			}
		})
	}
}
