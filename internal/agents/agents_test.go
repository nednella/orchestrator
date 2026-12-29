package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/claude"
)

func TestCheckInstalled(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	empty := t.TempDir()
	tests := []struct {
		name string
		env  []string
		want string
	}{
		{"claude on PATH", []string{"PATH=" + bin}, ""},
		{"claude in a later folder", []string{"PATH=" + empty + string(os.PathListSeparator) + bin}, ""},
		{"claude not on PATH", []string{"PATH=" + empty}, "claude is not installed: install it or put it on PATH"},
		{"no PATH", []string{}, "claude is not installed: install it or put it on PATH"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := New(nil, tt.env).CheckInstalled(claude.Provider{})
			if got := fmt.Sprint(err); (err == nil) != (tt.want == "") || err != nil && got != tt.want {
				t.Errorf("CheckInstalled = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestTheDefaultAgent(t *testing.T) {
	tests := []struct {
		name string
		env  []string
		want string
	}{
		{"the settings folder", []string{"HOME=/h", "CLAUDE_CONFIG_DIR=/c"}, "/c"},
		{"under home", []string{"HOME=/h"}, "/h/.claude"},
		{"no home", []string{}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := New([]string{"/d"}, tt.env).Default()
			if want := (claude.Provider{ConfigDir: tt.want, Dirs: []string{"/d"}, Environ: tt.env}); !reflect.DeepEqual(got, want) {
				t.Errorf("Default() = %#v, want %#v", got, want)
			}
		})
	}
}

func TestConnector(t *testing.T) {
	for name, want := range map[string]string{"": "claude", "claude": "claude", "agy": "agy", "codex": "codex"} {
		if c, err := Connector(name); err != nil || c.Name() != want {
			t.Errorf("Connector(%q) = %v, %v, want %s", name, c, err, want)
		}
	}
	if c, err := Connector("other"); err == nil {
		t.Errorf("Connector(other) = %v, want an error", c)
	}
}

func TestTheAppOffersEachAgentsModels(t *testing.T) {
	r := New(nil, nil)
	for model, want := range map[string]string{"agy/gemini-4-neon": "agy", "codex/gpt-6-luna": "codex"} {
		if p, err := r.Of(model); err != nil || p.Name() != want {
			t.Errorf("Of(%s) = %v, %v, want %s", model, p, err, want)
		}
		if err := ValidModel(model, "high"); err != nil {
			t.Errorf("ValidModel(%s) = %v, want any model while %s has not listed its own", model, err, want)
		}
	}
}

// other is a second agent, which runs as claude does.
type other struct{ claude.Provider }

func (other) Name() string { return "other" }

func (other) Command(agent.Launch) []string { return []string{"other-cli"} }

func (other) ValidModel(model, effort string) error {
	return agent.CheckModel("other", []agent.Model{{ID: "other/claude-opus-5-5", Efforts: []agent.Effort{{ID: "low"}}}}, model, effort)
}

func TestAModelsPrefixPicksItsAgent(t *testing.T) {
	t.Parallel()
	r := Registry{Providers: []agent.Provider{claude.Provider{}, other{}}}
	tests := []struct{ model, effort, agent, err string }{
		{"", "", "claude", ""},
		{"opus", "ultracode", "claude", ""},
		{"claude-opus-5-5", "low", "claude", ""},
		{"other/claude-opus-5-5", "low", "other", ""},
		{"other/claude-opus-5-5", "high", "other", `other/claude-opus-5-5 takes an effort of low, not "high"`},
		{"other/sonnet", "", "other", `other has no model "other/sonnet"`},
		{"claude/opus", "", "claude", `claude has no model "claude/opus"`},
		{"nobody/opus", "", "", `model "nobody/opus" is for the agent "nobody", which orchestrator does not run`},
		{"/opus", "", "claude", `model "/opus" is not a model name`},
	}
	for _, tt := range tests {
		got := ""
		if p, err := r.Of(tt.model); err == nil {
			got = p.Name()
		}
		if got != tt.agent {
			t.Errorf("Of(%q) = %q, want %q", tt.model, got, tt.agent)
		}
		msg := ""
		if err := r.ValidModel(tt.model, tt.effort); err != nil {
			msg = err.Error()
		}
		if msg != tt.err {
			t.Errorf("ValidModel(%q, %q) = %q, want %q", tt.model, tt.effort, msg, tt.err)
		}
	}
}
