package mcp

import "testing"

func TestServerIsOrchestrator(t *testing.T) {
	if Server != "orchestrator" {
		t.Errorf("Server = %q, want orchestrator", Server)
	}
}
