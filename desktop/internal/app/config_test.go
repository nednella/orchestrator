package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// useConfig points the app at a throwaway config file listing the given projects.
func useConfig(t *testing.T, body string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ORCHESTRATOR_CONFIG", path)
}

func TestLoadConfigPicksTheProject(t *testing.T) {
	root := t.TempDir()
	api, web, deep, other := filepath.Join(root, "api"), filepath.Join(root, "web"), filepath.Join(root, "api", "pkg"), filepath.Join(root, "other")
	for _, d := range []string{api, web, deep, other} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	useConfig(t, "projects:\n  - {name: api, directory: "+api+"}\n  - {name: web, directory: "+web+"}\n")

	tests := []struct {
		name, dir, want string
	}{
		{"a folder inside a project", deep, "api"},
		{"a project's folder", web, "web"},
		{"a folder in no project", other, "other"},
		{"Finder starts in the root, so the first project", "/", "api"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("ORCHESTRATOR_DIR", tt.dir)
			cfg, err := Load()
			if err != nil || cfg.Project.Name != tt.want {
				t.Errorf("project = %q, %v; want %q", cfg.Project.Name, err, tt.want)
			}
		})
	}

	t.Run("Finder with no projects falls back to the home folder", func(t *testing.T) {
		useConfig(t, "projects: []\n")
		t.Setenv("ORCHESTRATOR_DIR", "/")
		cfg, err := Load()
		if err != nil || cfg.Project.Dir != home {
			t.Errorf("project = %+v, %v; want the home folder %s", cfg.Project, err, home)
		}
	})
}

func TestLoadConfigRejectsABrokenFile(t *testing.T) {
	useConfig(t, "projects:\n  - {name: api}\n")
	if _, err := Load(); err == nil {
		t.Error("a project without a folder was accepted")
	}
}

func TestLoadConfigRunsHooksWithTheAppsOwnBinary(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "orchestrator"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ORCHESTRATOR_DIR", t.TempDir())
	useConfig(t, "projects: []\n")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	own, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if real, err := filepath.EvalSymlinks(own); err == nil {
		own = real
	}
	if cfg.Binary != own {
		t.Errorf("binary = %q, want the app's own %q and not %q", cfg.Binary, own, filepath.Join(bin, "orchestrator"))
	}
}

// The app passes its environment on to what it starts, so it takes the token out.
func TestLoadTakesTheGitHubTokenOutOfTheEnvironment(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ORCHESTRATOR_DIR", t.TempDir())
	useConfig(t, "projects: []\n")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "a-token")
	cfg, err := Load()
	if err != nil || cfg.GitHubToken != "a-token" {
		t.Fatalf("Load gave the token = %v, %v", cfg.GitHubToken == "a-token", err)
	}
	for _, env := range [][]string{os.Environ(), cfg.Env, cfg.Agents.Env} {
		if strings.Contains(strings.Join(env, "\n"), "a-token") {
			t.Error("the environment still holds the token")
		}
	}
}
