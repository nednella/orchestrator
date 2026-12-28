package agy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/prompts"
)

// lister is a Provider whose `agy models` runs script, and a function that counts its runs.
func lister(t *testing.T, script string) (Provider, func() int) {
	t.Helper()
	dir := t.TempDir()
	runs := filepath.Join(dir, "runs")
	script = "#!/bin/sh\necho \"$@\" >> '" + runs + "'\n" + script + "\n"
	if err := os.WriteFile(filepath.Join(dir, "agy"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return New([]string{"PATH=" + dir + ":/usr/bin:/bin"}), func() int {
		data, _ := os.ReadFile(runs)
		return strings.Count(string(data), "models\n")
	}
}

func TestReadModels(t *testing.T) {
	low, high, xhigh := agent.Effort{ID: "low", Label: "Low"}, agent.Effort{ID: "high", Label: "High"}, agent.Effort{ID: "xhigh", Label: "Extra High"}
	got := readModels("Available models:\n" +
		"gemini-4-neon-high\tGemini Neon (High)\n" +
		"gemini-4-neon-low\tGemini Neon (Low)\n" +
		"claude-opus-5-5-xhigh\tClaude Opus 5.5 (xhigh)\n" +
		"gpt-oss-low\tGPT-OSS 120B\n")
	want := []agent.Model{
		{ID: "agy/gemini-4-neon", Name: "Gemini Neon", Short: "Gemini Neon", Full: "agy/gemini-4-neon", Efforts: []agent.Effort{low, high}},
		{ID: "agy/claude-opus-5-5", Name: "Claude Opus 5.5", Short: "Claude Opus 5.5", Full: "agy/claude-opus-5-5", Efforts: []agent.Effort{xhigh}},
		{ID: "agy/gpt-oss-low", Name: "GPT-OSS 120B", Short: "GPT-OSS 120B", Full: "agy/gpt-oss-low"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("readModels =\n%+v, want\n%+v", got, want)
	}
}

func TestTheModelsAreListedOnce(t *testing.T) {
	p, runs := lister(t, `printf 'gemini-4-neon-low\tGemini Neon (Low)\n'`)
	if err := p.ValidModel("agy/unheard-of", "high"); err != nil {
		t.Errorf("a model before agy listed any: %v", err)
	}
	for range 3 {
		models, err := p.Models(t.Context())
		if err != nil || len(models) != 1 {
			t.Fatalf("Models = %v, %v", models, err)
		}
	}
	if runs() != 1 {
		t.Errorf("agy listed its models %d times, want once", runs())
	}
	if err := p.ValidModel("agy/gemini-4-neon", "low"); err != nil {
		t.Error(err)
	}
	if p.ValidModel("agy/unheard-of", "") == nil || p.ValidModel("agy/gemini-4-neon", "max") == nil {
		t.Error("a model or an effort that agy does not list passes")
	}
}

func TestAnOldListIsGivenWhileAgyListsAgain(t *testing.T) {
	p, runs := lister(t, `echo broken >&2; exit 1`)
	old := []agent.Model{{ID: "agy/old"}}
	p.catalog.models, p.catalog.at = old, time.Now().Add(-listFresh-time.Second)
	for range 2 {
		if models, err := p.Models(t.Context()); err != nil || !reflect.DeepEqual(models, old) {
			t.Fatalf("Models = %v, %v, want the last good list", models, err)
		}
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
			p.catalog.mu.Lock()
			ended := p.catalog.listing == nil
			p.catalog.mu.Unlock()
			if ended {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("agy still lists")
			}
		}
	}
	if runs() != 2 {
		t.Errorf("agy was asked %d times, want again after it failed", runs())
	}
}

func TestModelsThatCannotBeRead(t *testing.T) {
	for script, want := range map[string]string{
		// What agy writes when nobody is signed in.
		"echo 'Fetching available models...' >&2; echo 'Error: Please sign in to view available models. Launch the CLI without arguments to sign in.' >&2; exit 1": "agy models: exit status 1: Error: Please sign in to view available models.",
		"echo none": "lists none",
	} {
		p, _ := lister(t, script)
		if models, err := p.Models(t.Context()); models != nil || err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Models = %v, %v, want an error with %q", models, err, want)
		}
	}
	if _, err := New([]string{"PATH=" + t.TempDir()}).Models(t.Context()); err == nil {
		t.Error("a missing agy gives models")
	}
}

func TestASlowListIsNotWaitedForPastTheContext(t *testing.T) {
	p, runs := lister(t, `sleep 1; printf 'gemini-4-neon-low\tGemini Neon (Low)\n'`)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := p.Models(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Models = %v", err)
	}
	if models, err := p.Models(t.Context()); err != nil || len(models) != 1 || runs() != 1 {
		t.Errorf("Models = %v, %v after %d runs, want the list the first call began", models, err, runs())
	}
}

func TestProjectRules(t *testing.T) {
	for _, tt := range []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"only CLAUDE.md", map[string]string{"CLAUDE.md": "Use tabs."}, prompts.ProjectRules("CLAUDE.md", "Use tabs.")},
		{"with AGENTS.md", map[string]string{"CLAUDE.md": "Use tabs.", "AGENTS.md": "x"}, ""},
		{"with GEMINI.md", map[string]string{"CLAUDE.md": "Use tabs.", "GEMINI.md": "x"}, ""},
		{"a long CLAUDE.md", map[string]string{"CLAUDE.md": "é" + strings.Repeat("a", maxRules-3) + "éb"}, prompts.CutProjectRules("CLAUDE.md", "é"+strings.Repeat("a", maxRules-3))},
		{"an empty CLAUDE.md", map[string]string{"CLAUDE.md": " \n"}, ""},
		{"none", nil, ""},
	} {
		dir := t.TempDir()
		for name, text := range tt.files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if got := projectRules(dir); got != tt.want {
			t.Errorf("%s: projectRules = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestProjectRulesStayInTheProject(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(outside, []byte("a key"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, make := range map[string]func(path string) error{
		"a link that leads out": func(path string) error { return os.Symlink(outside, path) },
		"a folder":              func(path string) error { return os.Mkdir(path, 0o700) },
		"a pipe":                func(path string) error { return syscall.Mkfifo(path, 0o600) },
	} {
		dir := t.TempDir()
		if err := make(filepath.Join(dir, "CLAUDE.md")); err != nil {
			t.Fatal(err)
		}
		if got := projectRules(dir); got != "" {
			t.Errorf("%s: projectRules = %q", name, got)
		}
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "RULES.md"), []byte("Use tabs."), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("RULES.md", filepath.Join(dir, "CLAUDE.md")); err != nil {
		t.Fatal(err)
	}
	if got, want := projectRules(dir), prompts.ProjectRules("CLAUDE.md", "Use tabs."); got != want {
		t.Errorf("a link inside the project: projectRules = %q, want %q", got, want)
	}
}
