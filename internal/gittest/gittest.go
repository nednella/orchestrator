// Package gittest runs git for tests. A test that a git hook or git rebase --exec runs inherits GIT_DIR and its kin,
// and they point every git the test runs at the repo the tests run in, whatever folder it is given.
package gittest

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nednella/orchestrator/internal/environ"
)

// parent names what a parent git may set that changes which repo git finds.
var parent = slices.Concat(environ.GitRepo, []string{"GIT_CEILING_DIRECTORIES"})

// Env is the process's environment without what a parent git set to point git at its repo.
func Env() []string { return environ.Without(os.Environ(), parent...) }

// noConfig is what keeps the owner's git config out of git: no global or system config file, and no config folder, whose
// git/ignore file git reads by itself, so an ignore rule of the owner's never hides a file from a test.
func noConfig() []string {
	return []string{"GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_SYSTEM=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "XDG_CONFIG_HOME=" + filepath.Join(os.TempDir(), "gittest-no-config")}
}

// Command is git with args in dir, in Env, with no global or system config.
func Command(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = environ.With(Env(), noConfig()...)
	return cmd
}

// Isolate takes the owner's git config out of every git this process runs, the app's own included, and returns what puts
// it back. A package's TestMain calls it, so no test depends on what the machine it runs on has set.
func Isolate() (restore func()) {
	type saved struct {
		key, value string
		set        bool
	}
	var was []saved
	for _, kv := range noConfig() {
		key, value, _ := strings.Cut(kv, "=")
		old, set := os.LookupEnv(key)
		was = append(was, saved{key, old, set})
		os.Setenv(key, value)
	}
	return func() {
		for _, s := range was {
			if s.set {
				os.Setenv(s.key, s.value)
			} else {
				os.Unsetenv(s.key)
			}
		}
	}
}

// Run runs Command as the user t, with main as the first branch, commits unsigned and no maintenance, which git would
// leave running in the repo after it exits, and returns what git printed, trimmed. A git that fails fails the test.
func Run(t testing.TB, dir string, args ...string) string {
	t.Helper()
	out, err := Command(dir, append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "init.defaultBranch=main", "-c", "maintenance.auto=false"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v: %s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

// Unchanged reads every file under dir, and gives back a check that fails the test, naming each file that is new, gone
// or different, if dir no longer holds the same.
func Unchanged(t testing.TB, dir string) (check func()) {
	t.Helper()
	before := files(t, dir)
	return func() {
		t.Helper()
		after := files(t, dir)
		var changed []string
		for path, text := range before {
			if now, ok := after[path]; !ok || now != text {
				changed = append(changed, path)
			}
		}
		for path := range after {
			if _, ok := before[path]; !ok {
				changed = append(changed, path)
			}
		}
		if len(changed) > 0 {
			slices.Sort(changed)
			t.Errorf("%s changed: %s", dir, strings.Join(changed, ", "))
		}
	}
}

func files(t testing.TB, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		rel, _ := filepath.Rel(dir, path)
		out[rel] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
