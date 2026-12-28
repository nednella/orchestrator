package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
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
		{"claude not on PATH", []string{"PATH=" + empty}, "claude is not installed: it is not on PATH"},
		{"no PATH", []string{}, "claude is not installed: it is not on PATH"},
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
			if want := (claude.Provider{ConfigDir: tt.want, Dirs: []string{"/d"}}); !reflect.DeepEqual(got, want) {
				t.Errorf("Default() = %#v, want %#v", got, want)
			}
		})
	}
}

func TestConnector(t *testing.T) {
	for name, want := range map[string]string{"": "claude", "claude": "claude", "agy": "agy"} {
		if c, err := Connector(name); err != nil || c.Name() != want {
			t.Errorf("Connector(%q) = %v, %v, want %s", name, c, err, want)
		}
	}
	if c, err := Connector("other"); err == nil {
		t.Errorf("Connector(other) = %v, want an error", c)
	}
}

func TestTheAppDoesNotOfferAgy(t *testing.T) {
	r := New(nil, nil)
	if p, err := r.Named("agy"); err == nil {
		t.Errorf("Named(agy) = %v, want an error", p)
	}
	if err := r.ValidModel("agy/gemini-4-neon", ""); err == nil {
		t.Error("ValidModel takes a model of agy")
	}
	if got := r.Programs(); !slices.Equal(got, []string{"claude"}) {
		t.Errorf("Programs() = %q, want claude alone", got)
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
		{"other/claude-opus-5-5", "high", "other", `other takes an effort of low, not "high"`},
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
	if got := r.Programs(); !slices.Equal(got, []string{"claude", "other-cli"}) {
		t.Errorf("Programs() = %q", got)
	}
}
