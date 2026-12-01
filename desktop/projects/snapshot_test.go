package projects_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nednella/orchestrator/desktop/internal/app"
	"github.com/nednella/orchestrator/desktop/internal/apptest"
	"github.com/nednella/orchestrator/desktop/projects"
)

func useConfig(t *testing.T, body string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ORCHESTRATOR_CONFIG", path)
}

func snapshot(cfg app.Config) projects.Snapshot {
	a := app.New(cfg, app.Host{Emit: func(string, any) {}, Clipboard: func(string) {}}, apptest.NoGH, apptest.NoStream, apptest.NoClaude)
	for _, svc := range a.Services() {
		if s, ok := svc.(*projects.Service); ok {
			return s.Snapshot()
		}
	}
	return projects.Snapshot{}
}

// Not parallel: it sets the process environment.
func TestSnapshotListsTheProjectsOnce(t *testing.T) {
	root := t.TempDir()
	api := filepath.Join(root, "api")
	if err := os.MkdirAll(api, 0o700); err != nil {
		t.Fatal(err)
	}
	useConfig(t, "projects:\n  - {name: api, directory: "+api+"}\n")

	t.Run("a configured project is current", func(t *testing.T) {
		t.Setenv("ORCHESTRATOR_DIR", api)
		cfg, err := app.Load()
		if err != nil {
			t.Fatal(err)
		}
		snap := snapshot(cfg)
		if snap.Project.Name != "api" || len(snap.Projects) != 1 {
			t.Errorf("snapshot = %+v", snap)
		}
	})

	t.Run("a folder in no project is listed too", func(t *testing.T) {
		scratch := filepath.Join(root, "scratch")
		if err := os.MkdirAll(scratch, 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("ORCHESTRATOR_DIR", scratch)
		cfg, err := app.Load()
		if err != nil {
			t.Fatal(err)
		}
		snap := snapshot(cfg)
		if snap.Project.Name != "scratch" || len(snap.Projects) != 2 || snap.Projects[1].Name != "scratch" {
			t.Errorf("snapshot = %+v", snap)
		}
	})
}

// Not parallel: it sets the process environment.
func TestSnapshotNamesTheMachineFromOneRead(t *testing.T) {
	dir := t.TempDir()
	useConfig(t, "projects:\n  - {name: api, directory: "+dir+"}\n")
	t.Setenv("ORCHESTRATOR_DIR", dir)
	cfg, err := app.Load()
	if err != nil {
		t.Fatal(err)
	}
	reads := 0
	machine := func() string {
		reads++
		return "Studio Mac"
	}
	a := app.New(cfg, app.Host{Emit: func(string, any) {}, Clipboard: func(string) {}, Machine: machine}, apptest.NoGH, apptest.NoStream, apptest.NoClaude)
	for _, svc := range a.Services() {
		s, ok := svc.(*projects.Service)
		if !ok {
			continue
		}
		for range 2 {
			if got := s.Snapshot().Machine; got != "Studio Mac" {
				t.Errorf("machine = %q", got)
			}
		}
	}
	if reads != 1 {
		t.Errorf("read the machine name %d times, want once", reads)
	}
}

func TestASwitchFindsTheProjectsRepoKnown(t *testing.T) {
	t.Parallel()
	other := t.TempDir()
	h := apptest.NewWith(t, apptest.Options{ProjectExtra: "  - name: other\n    directory: " + other + "\n"})
	apptest.Eventually(t, "the repo of the project that is not current", func() bool {
		for _, p := range h.Snapshot().Projects {
			if p.Dir == other {
				return p.Repo == "acme/widgets"
			}
		}
		return false
	})
	asked := h.GH.Calls("repo view")
	snap, err := h.SwitchProject("other")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Project.Repo != "acme/widgets" {
		t.Errorf("repo = %q", snap.Project.Repo)
	}
	if got := h.GH.Calls("repo view"); got != asked {
		t.Errorf("the switch asked gh for the repo again: %d calls, want %d", got, asked)
	}
}
