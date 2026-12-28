package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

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
			err := Registry{Env: tt.env}.CheckInstalled(claude.Provider{})
			if got := fmt.Sprint(err); (err == nil) != (tt.want == "") || err != nil && got != tt.want {
				t.Errorf("CheckInstalled = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestRegistryProvider(t *testing.T) {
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
			got := Registry{Dirs: []string{"/d"}, Env: tt.env}.Provider()
			if want := (claude.Provider{ConfigDir: tt.want, Dirs: []string{"/d"}}); !reflect.DeepEqual(got, want) {
				t.Errorf("Provider() = %#v, want %#v", got, want)
			}
		})
	}
}

func TestConnector(t *testing.T) {
	for _, name := range []string{"", "claude"} {
		if c, err := Connector(name); err != nil || c.Name() != "claude" {
			t.Errorf("Connector(%q) = %v, %v, want claude", name, c, err)
		}
	}
	if c, err := Connector("other"); err == nil {
		t.Errorf("Connector(other) = %v, want an error", c)
	}
}
