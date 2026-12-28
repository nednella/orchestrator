package apptest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// agyOnPath puts the stand-in agy beside the stand-in claude, so no test runs the real one. It lists two models, tells one
// limit of its plan, and under a host it answers messages as agytest.Run says. AgyAs changes it.
func (h *Harness) agyOnPath(t *testing.T) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf(`#!/bin/sh
[ -f %[1]q ] && . %[1]q
if [ "$1" = models ]; then
	printf 'gemini-4-neon-high\tGemini Neon (High)\ngemini-4-neon-low\tGemini Neon (Low)\nclaude-opus-5-5-low\tClaude Opus 5.5 (Low)\n'
	exit
fi
if [ "$1" = usage ]; then
	echo '{"command":{"data":{"groups":[{"name":"Gemini Models","buckets":[{"id":"gemini-5h","window":"5h","remaining_fraction":0.5}]}]}}}'
	exit
fi
f=%[2]q/"$(echo "$ORCHESTRATOR_THREAD" | tr / _)"
env > "$f.env"
printf '%%s\n' "$@" > "$f.args"
FAKE_AGY_RECORD="$f.stdin" exec %[3]q
`, h.agySettings(), h.claudeDir, self)
	if err := os.WriteFile(filepath.Join(h.claudeDir, "agy"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
}

func (h *Harness) agySettings() string { return filepath.Join(h.claudeDir, "agy-settings") }

// AgyAs sets variables of the stand-in agy, as FAKE_AGY_VERSION=1.0.0, for its next starts; with none it is itself again.
func (h *Harness) AgyAs(t *testing.T, vars map[string]string) {
	t.Helper()
	script := ""
	for name, value := range vars {
		script += fmt.Sprintf("export %s='%s'\n", name, value)
	}
	if err := os.WriteFile(h.agySettings(), []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
}

// AgyRequest is a line the thread's stand-in agy has read.
type AgyRequest struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

// AgyRequests are the requests of the method that the thread's stand-in agy has read so far, over all its runs.
func (h *Harness) AgyRequests(t *testing.T, id, method string) (requests []AgyRequest) {
	t.Helper()
	for _, line := range h.Stdin(t, id) {
		var r AgyRequest
		if json.Unmarshal([]byte(line), &r) == nil && r.Method == method {
			requests = append(requests, r)
		}
	}
	return requests
}
