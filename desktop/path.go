package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/nednella/orchestrator/internal/agents"
)

const (
	shellPathBudget = 3 * time.Second
	// shellPathGrace is how long the PATH may still come once the shell has ended, for a profile that leaves a process with
	// the shell's stdout open.
	shellPathGrace = 100 * time.Millisecond
)

// installFolders are where Homebrew and the agents' own installers put a command, for a login shell that does not add
// them or does not answer.
func installFolders() []string {
	folders := []string{"/opt/homebrew/bin"}
	if home, err := os.UserHomeDir(); err == nil {
		folders = append(folders, filepath.Join(home, ".local", "bin"))
	}
	return folders
}

// fixPath completes the PATH when a tool we run is missing on it: an app started from Finder gets a minimal one, and one
// started another way may lack only the folder of an agent, which the app would then leave out without a word. The
// login shell's PATH leads when a tool that every thread needs is missing; else it only adds folders after the ones there.
func fixPath() error {
	registry := agents.New(nil, nil)
	minimal := registry.CheckInstalled(registry.Default()) != nil
	for _, tool := range []string{"tmux", "gh"} {
		if _, err := exec.LookPath(tool); err != nil {
			minimal = true
		}
	}
	if !minimal && len(registry.Installed()) == len(registry.Providers) {
		return nil
	}
	own := filepath.SplitList(os.Getenv("PATH"))
	login, err := loginPath()
	folders := slices.Concat(own, login)
	if minimal {
		folders = slices.Concat(login, own)
	}
	var path []string
	for _, dir := range append(folders, installFolders()...) {
		if dir != "" && !slices.Contains(path, dir) {
			path = append(path, dir)
		}
	}
	return errors.Join(err, os.Setenv("PATH", strings.Join(path, string(os.PathListSeparator))))
}

// loginPath is the folders on the login shell's PATH.
func loginPath() ([]string, error) {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}
	ctx, cancel := context.WithTimeout(context.Background(), shellPathBudget)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-lic", "echo -n $PATH")
	cmd.WaitDelay = shellPathGrace
	out, err := cmd.Output()
	if err != nil && (len(out) == 0 || !errors.Is(err, exec.ErrWaitDelay)) {
		return nil, fmt.Errorf("reading PATH from %s: %w", shell, err)
	}
	// Interactive shells may print a banner first; the PATH is the last line.
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	return filepath.SplitList(strings.TrimSpace(lines[len(lines)-1])), nil
}

// fixLocale gives an app started from Finder a UTF-8 locale, so the agents' shells handle non-ASCII text.
func fixLocale() {
	if os.Getenv("LC_ALL") == "" && os.Getenv("LANG") == "" {
		_ = os.Setenv("LANG", "en_US.UTF-8")
	}
}
