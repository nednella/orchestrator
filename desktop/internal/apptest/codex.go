package apptest

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// codexOnPath puts the stand-in codex beside the stand-in claude, so no test runs the real one. It answers messages as
// codextest.Run says, for a thread and for the app's own questions alike. CodexAs changes it.
func (h *Harness) codexOnPath(t *testing.T) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf(`#!/bin/sh
[ -f %[1]q ] && . %[1]q
f=%[2]q/"$(echo "${ORCHESTRATOR_THREAD:-app-codex}" | tr / _)"
env > "$f.env"
printf '%%s\n' "$@" > "$f.args"
FAKE_CODEX_RECORD="$f.stdin" exec %[3]q
`, h.codexSettings(), h.claudeDir, self)
	if err := os.WriteFile(filepath.Join(h.claudeDir, "codex"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
}

func (h *Harness) codexSettings() string { return filepath.Join(h.claudeDir, "codex-settings") }

// CodexAs sets variables of the stand-in codex, as FAKE_CODEX_VERSION=0.1.0, for its next starts; with none it is itself
// again.
func (h *Harness) CodexAs(t *testing.T, vars map[string]string) {
	t.Helper()
	setVars(t, h.codexSettings(), vars)
}
