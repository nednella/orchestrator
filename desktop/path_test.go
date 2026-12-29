package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agents"
)

func TestFixPath(t *testing.T) {
	registry := agents.New(nil, nil)
	command := func(p agent.Provider) string { return p.Command(agent.Launch{})[0] }
	needed := []string{"tmux", "gh", command(registry.Default())}
	var others []string
	for _, p := range registry.Providers[1:] {
		others = append(others, command(p))
	}
	folder := func(t *testing.T, commands ...string) string {
		t.Helper()
		dir := t.TempDir()
		for _, name := range commands {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	all, some, rest, empty, home := folder(t, append(others, needed...)...), folder(t, needed...), folder(t, others...), folder(t), t.TempDir()
	shell := filepath.Join(t.TempDir(), "shell")
	if err := os.WriteFile(shell, []byte("#!/bin/sh\n[ -n \"$LOGIN_PATH\" ] && printf '%s' \"$LOGIN_PATH\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	// macOS takes seconds to check a new script at its first run, which fixPath does not wait for.
	_ = exec.Command(shell).Run()
	install := []string{"/opt/homebrew/bin", filepath.Join(home, ".local", "bin")}
	path := func(folders ...string) string { return strings.Join(folders, ":") }
	for _, tt := range []struct {
		name, own string
		login     string // what the login shell prints, "" for one that fails
		want      string
		fails     bool
	}{
		{"every tool is there", all, path(rest, all), all, false},
		{"started from Finder", empty, "welcome\n" + path(rest, some), path(append([]string{rest, some, empty}, install...)...), false},
		{"only another agent is missing", some, path(rest, some), path(append([]string{some, rest}, install...)...), false},
		{"a login shell that lacks the agent too", some, some, path(append([]string{some}, install...)...), false},
		{"a login shell that fails", empty, "", path(append([]string{empty}, install...)...), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("LOGIN_PATH", tt.login)
			t.Setenv("SHELL", shell)
			t.Setenv("HOME", home)
			t.Setenv("PATH", tt.own)
			if err := fixPath(); (err != nil) != tt.fails {
				t.Errorf("fixPath = %v, want an error: %v", err, tt.fails)
			}
			if got := os.Getenv("PATH"); got != tt.want {
				t.Errorf("PATH = %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestAShellProfileThatLeavesAProcess(t *testing.T) {
	for name, tt := range map[string]struct {
		script string
		want   string // "" for an error
	}{
		"after the PATH":      {"sleep 5 &\nprintf /from/login\n", "/from/login"},
		"with no PATH":        {"sleep 5 &\n", ""},
		"and does not answer": {"sleep 5 &\nprintf /half\nsleep 5\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			shell := filepath.Join(t.TempDir(), "shell")
			if err := os.WriteFile(shell, []byte("#!/bin/sh\n[ $# = 0 ] && exit\n"+tt.script), 0o700); err != nil {
				t.Fatal(err)
			}
			// macOS takes seconds to check a new script at its first run.
			_ = exec.Command(shell).Run()
			t.Setenv("SHELL", shell)
			began := time.Now()
			got, err := loginPath()
			if took := time.Since(began); took > shellPathBudget+time.Second {
				t.Errorf("the shell held the app for %v", took)
			}
			if path := strings.Join(got, ":"); path != tt.want || (err != nil) != (tt.want == "") {
				t.Errorf("the PATH is %q, %v, want %q", path, err, tt.want)
			}
		})
	}
}

func TestFixLocale(t *testing.T) {
	t.Setenv("LANG", "")
	t.Setenv("LC_ALL", "")
	fixLocale()
	if got := os.Getenv("LANG"); got != "en_US.UTF-8" {
		t.Errorf("LANG = %q", got)
	}
	t.Setenv("LANG", "de_DE.UTF-8")
	fixLocale()
	if got := os.Getenv("LANG"); got != "de_DE.UTF-8" {
		t.Errorf("an existing locale was replaced by %q", got)
	}
}
