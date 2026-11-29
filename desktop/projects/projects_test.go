package projects_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/nednella/orchestrator/desktop/internal/app"
	"github.com/nednella/orchestrator/desktop/projects"
	"github.com/nednella/orchestrator/desktop/threads"
	"github.com/nednella/orchestrator/internal/environ"
	"github.com/nednella/orchestrator/internal/project"
)

func TestProjects(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	root := t.TempDir()
	other, clash := filepath.Join(root, "a", "other"), filepath.Join(root, "b", "other")
	for _, d := range []string{other, clash} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	snap, err := h.AddProjectDir(other)
	if err != nil || snap.Project.Name != "other" || snap.Project.Dir != other {
		t.Fatalf("AddProjectDir = %+v, %v", snap.Project, err)
	}
	if again, err := h.AddProjectDir(other); err != nil || len(again.Projects) != 2 {
		t.Errorf("adding the same folder twice: %d projects, %v", len(again.Projects), err)
	}
	if snap, err = h.AddProjectDir(clash); err != nil || snap.Project.Name != "other-2" {
		t.Errorf("name clash gave %+v, %v", snap.Project, err)
	}
	if _, err := h.AddProjectDir(filepath.Join(root, "missing")); err == nil {
		t.Error("a folder that does not exist was accepted")
	}

	cfg, err := project.Load(h.Conf)
	if err != nil || len(cfg.Projects) != 3 || len(cfg.Projects[0].QueueSections) != 3 {
		t.Fatalf("saved config = %+v, %v", cfg, err)
	}
	if got := projects.ReadLast(h.State); got != "other-2" {
		t.Errorf("last project = %q", got)
	}

	t.Run("picker", func(t *testing.T) {
		if dir, err := h.PickFolder(); err != nil || dir != "" {
			t.Errorf("a cancelled picker gave %q, %v", dir, err)
		}
		picked := filepath.Join(root, "c", "picked")
		if err := os.MkdirAll(picked, 0o700); err != nil {
			t.Fatal(err)
		}
		h.Rec.SetPick(picked)
		if dir, err := h.PickFolder(); err != nil || dir != picked {
			t.Errorf("picked folder = %q, %v", dir, err)
		}
	})

	t.Run("a folder that is not there is made on request", func(t *testing.T) {
		made := filepath.Join(root, "d", "made")
		if _, err := h.AddProjectDir(made); err == nil {
			t.Error("a missing folder was added without being made")
		}
		if snap, err := h.AddProjectDirCreating(made); err != nil || snap.Project.Dir != made || !exists(made) {
			t.Errorf("AddProjectDirCreating = %+v, %v", snap.Project, err)
		}
	})

	t.Run("projects event", func(t *testing.T) {
		added := filepath.Join(root, "e", "added")
		if err := os.MkdirAll(added, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := h.AddProjectDir(added); err != nil {
			t.Fatal(err)
		}
		eventually(t, "a projects event with the added project", func() bool {
			list, _ := h.Rec.Last("projects").([]threads.Project)
			return slices.ContainsFunc(list, func(p threads.Project) bool { return p.Dir == added })
		})

		a, err := h.StartThread("a", "")
		if err != nil {
			t.Fatal(err)
		}
		h.Threads().Refresh()
		sent := h.Rec.Count("projects")
		h.Observe(t, a.ID, "PreToolUse", `{"tool_name":"Edit"}`)
		h.Threads().Refresh()
		if n := h.Rec.Count("projects"); n != sent {
			t.Errorf("a change of a thread's state sent the projects %d more times", n-sent)
		}
	})

	t.Run("last project at start", func(t *testing.T) {
		if _, err := h.SwitchProject("other-2"); err != nil {
			t.Fatal(err)
		}
		cfg, err := app.LoadEnv(environ.With(h.Env, "ORCHESTRATOR_DIR=/"))
		if err != nil || cfg.Project.Name != "other-2" {
			t.Errorf("from Finder: %+v, %v", cfg.Project, err)
		}
		if cfg, _ = app.LoadEnv(environ.With(h.Env, "ORCHESTRATOR_DIR="+h.Dir)); cfg.Project.Name != "main" {
			t.Errorf("inside a known folder: %q", cfg.Project.Name)
		}
		if err := projects.WriteLast(h.State, "gone"); err != nil {
			t.Fatal(err)
		}
		if cfg, _ = app.LoadEnv(environ.With(h.Env, "ORCHESTRATOR_DIR=/")); cfg.Project.Name != "main" {
			t.Errorf("unknown last project gave %q, want the first one", cfg.Project.Name)
		}
	})
}

func TestRegistryDir(t *testing.T) {
	t.Parallel()
	r := projects.NewRegistry("", project.Config{Projects: []project.Project{{Name: "Quiet Work", Dir: "/q"}}})
	for key, want := range map[string]string{"quiet-work": "/q", "unlisted": ""} {
		if got := r.Dir(key); got != want {
			t.Errorf("Dir(%q) = %q, want %q", key, got, want)
		}
	}
}

func TestRegistryListSkipsMissingFolders(t *testing.T) {
	t.Parallel()
	here := t.TempDir()
	path := filepath.Join(t.TempDir(), "config.yaml")
	r := projects.NewRegistry(path, project.Config{
		Projects: []project.Project{{Name: "here", Dir: here}, {Name: "elsewhere", Dir: filepath.Join(here, "missing")}},
	})
	if got := r.List(); len(got) != 1 || got[0].Name != "here" {
		t.Fatalf("List = %+v, want only here", got)
	}
	if _, err := r.Add(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	cfg, err := project.Load(path)
	if err != nil || len(cfg.Projects) != 3 || cfg.Projects[1].Name != "elsewhere" {
		t.Errorf("saved config = %+v, %v; want the missing project kept", cfg.Projects, err)
	}
}

// twoProjects is a registry over a config file that holds the projects a and b, and the file's path.
func twoProjects(t *testing.T) (*projects.Registry, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg := project.Config{Projects: []project.Project{{Name: "a", Dir: t.TempDir()}, {Name: "b", Dir: t.TempDir()}}}
	if err := project.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	return projects.NewRegistry(path, cfg), path
}

func keyOf(name string) string { return project.Project{Name: name}.Key() }

func names(list []project.Project) []string {
	out := []string{}
	for _, p := range list {
		out = append(out, p.Name)
	}
	return out
}

func TestRegistryRemove(t *testing.T) {
	t.Parallel()
	r, path := twoProjects(t)
	if err := r.Remove(keyOf("a")); err != nil {
		t.Fatal(err)
	}
	cfg, err := project.Load(path)
	if err != nil || !slices.Equal(names(cfg.Projects), []string{"b"}) {
		t.Errorf("saved config = %+v, %v; want only b", cfg.Projects, err)
	}
	if got := names(r.List()); !slices.Equal(got, []string{"b"}) {
		t.Errorf("List = %q, want only b", got)
	}
}

func TestRegistryRemoveUnknownKey(t *testing.T) {
	t.Parallel()
	r, path := twoProjects(t)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Remove("nope"); err != nil {
		t.Errorf("Remove of an unknown key = %v, want nil", err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Errorf("the config changed:\n%s\nwant\n%s", after, before)
	}
}

func TestRegistryRemoveKeepsAHandEdit(t *testing.T) {
	t.Parallel()
	r, path := twoProjects(t)
	cfg, err := project.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.EditorApp = "Zed"
	if err := project.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	if err := r.Remove(keyOf("a")); err != nil {
		t.Fatal(err)
	}
	cfg, err = project.Load(path)
	if err != nil || cfg.EditorApp != "Zed" || !slices.Equal(names(cfg.Projects), []string{"b"}) {
		t.Errorf("saved config = editor %q, projects %q, %v; want Zed and only b", cfg.EditorApp, names(cfg.Projects), err)
	}
}

func configEntry(t *testing.T, conf, key string) (project.Project, bool) {
	t.Helper()
	cfg, err := project.Load(conf)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(cfg.Projects, func(p project.Project) bool { return p.Key() == key })
	if i < 0 {
		return project.Project{}, false
	}
	return cfg.Projects[i], true
}

func listed(list []threads.Project, key string) bool {
	return slices.ContainsFunc(list, func(p threads.Project) bool { return p.Key == key })
}

func TestForgetProject(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	added, err := h.AddProjectDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	key := added.Project.Key

	snap, err := h.ForgetProject(key)
	if err != nil || snap.Project.Name != "main" || listed(snap.Projects, key) {
		t.Fatalf("ForgetProject = current %q, projects %+v, %v; want main and the project gone", snap.Project.Name, snap.Projects, err)
	}
	if got := projects.ReadLast(h.State); got != "main" {
		t.Errorf("last project = %q, want main", got)
	}
	eventually(t, "the forget to end", func() bool { return h.Rec.Count("forget:done") == 1 })
	if _, ok := configEntry(t, h.Conf, key); ok {
		t.Error("the forgotten project is still in the config")
	}
	if _, err := h.ForgetProject("main"); err == nil {
		t.Error("the only project was forgotten")
	}
}

func TestForgetThenAddGivesABareProject(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	dir := t.TempDir()
	added, err := h.AddProjectDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	key := added.Project.Key
	cfg, err := project.Load(h.Conf)
	if err != nil {
		t.Fatal(err)
	}
	for i := range cfg.Projects {
		if cfg.Projects[i].Key() == key {
			cfg.Projects[i].SetupCommand = "make setup"
		}
	}
	if err := project.Save(h.Conf, cfg); err != nil {
		t.Fatal(err)
	}
	s, err := h.StartThread("work", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.SettleThread(s.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the thread asleep", func() bool { got, _ := h.Thread(s.ID); return got.State == "settled" })

	if _, err := h.ForgetProject(key); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the forget to end", func() bool { return h.Rec.Count("forget:done") == 1 })
	snap, err := h.AddProjectDir(dir)
	if err != nil || !listed(snap.Projects, key) {
		t.Fatalf("AddProjectDir again = %+v, %v; want the project listed", snap.Projects, err)
	}
	if p, ok := configEntry(t, h.Conf, key); !ok || p.SetupCommand != "" {
		t.Errorf("the config entry = %+v, %v; want one with no setup_command", p, ok)
	}
	if got := h.Threads().ListOf(key); len(got) != 0 {
		t.Errorf("threads of the project added again = %+v, want none", got)
	}
}
