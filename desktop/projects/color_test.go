package projects_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nednella/orchestrator/desktop/internal/apptest"
	"github.com/nednella/orchestrator/desktop/threads"
	"github.com/nednella/orchestrator/internal/project"
)

func TestAProjectWithNoColorGetsOneWhenTheAppStarts(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	cfg, err := project.Load(h.Conf)
	if err != nil {
		t.Fatal(err)
	}
	color := cfg.Projects[0].Color
	if !slices.Contains(project.Colors, color) {
		t.Fatalf("the saved colour = %q, want one of %v", color, project.Colors)
	}
	if got := h.Snapshot().Project.Color; got != color {
		t.Errorf("the project's colour on screen = %q, want %q", got, color)
	}
}

func TestAnotherMachinesProjectGetsNoColor(t *testing.T) {
	t.Parallel()
	h := apptest.NewWith(t, apptest.Options{NoProject: true, AbsentProject: "api"})
	cfg, err := project.Load(h.Conf)
	if err != nil || len(cfg.Projects) != 1 || cfg.Projects[0].Color != "" {
		t.Errorf("saved config = %+v, %v; want the other machine's project as it was", cfg, err)
	}
	if got := h.Snapshot().Project; got.Dir != h.Dir || got.Color != "" {
		t.Errorf("the folder the app started in = %+v, want no colour, as the config does not hold it", got)
	}
}

func TestAddedProjectsGetColorsNoOtherProjectUses(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	root := t.TempDir()
	for _, name := range []string{"web", "docs"} {
		dir := filepath.Join(root, name)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := h.AddProjectDir(dir); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := project.Load(h.Conf)
	if err != nil || len(cfg.Projects) != 3 {
		t.Fatalf("saved config = %+v, %v", cfg, err)
	}
	var colors []string
	for _, p := range cfg.Projects {
		if !slices.Contains(project.Colors, p.Color) {
			t.Errorf("project %s has colour %q", p.Name, p.Color)
		}
		colors = append(colors, p.Color)
	}
	if len(slices.Compact(slices.Sorted(slices.Values(colors)))) != 3 {
		t.Errorf("colours = %v, want three different ones", colors)
	}
	for _, p := range h.Snapshot().Projects {
		if i := slices.IndexFunc(cfg.Projects, func(c project.Project) bool { return c.Name == p.Name }); i < 0 || cfg.Projects[i].Color != p.Color {
			t.Errorf("project %s shows colour %q, the config holds %+v", p.Name, p.Color, cfg.Projects)
		}
	}
}

func TestAProjectAddedByHandGetsAColorAtTheNextReload(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeConfig(t, path, "projects:\n  - name: p\n    directory: "+dir+"\n    color: teal\n")
	r := loadRegistry(t, path)

	writeConfig(t, path, "projects:\n  - name: p\n    directory: "+dir+"\n    color: teal\n  # added by hand\n  - name: q\n    directory: "+dir+"\n    color: crimson\n")
	if _, err := r.Reload(); err != nil {
		t.Fatal(err)
	}
	cfg, err := project.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Projects[1].Color; got == "teal" || !slices.Contains(project.Colors, got) {
		t.Errorf("the hand-added project's colour = %q, want a known one that p does not use", got)
	}
	if got := r.List()[1].Color; got != cfg.Projects[1].Color {
		t.Errorf("the registry holds %q, the file %q", got, cfg.Projects[1].Color)
	}
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), "# added by hand") {
		t.Errorf("the comment went:\n%s", data)
	}
}

func TestSetProjectColor(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	saved := func() string {
		t.Helper()
		cfg, err := project.Load(h.Conf)
		if err != nil {
			t.Fatal(err)
		}
		return cfg.Projects[0].Color
	}
	if err := h.SetProjectColor("main", "violet"); err != nil {
		t.Fatal(err)
	}
	if got := saved(); got != "violet" {
		t.Errorf("the saved colour = %q, want violet", got)
	}
	list, _ := h.Rec.Last("projects").([]threads.Project)
	if i := slices.IndexFunc(list, func(p threads.Project) bool { return p.Key == "main" }); i < 0 || list[i].Color != "violet" {
		t.Errorf("the projects event = %+v, want main in violet", list)
	}

	for range 20 {
		if err := h.SetProjectColor("main", ""); err != nil {
			t.Fatal(err)
		}
		if got := saved(); got == "violet" || !slices.Contains(project.Colors, got) {
			t.Fatalf("a random colour = %q, want a known one other than violet", got)
		}
		if err := h.SetProjectColor("main", "violet"); err != nil {
			t.Fatal(err)
		}
	}

	if err := h.SetProjectColor("main", "145"); err != nil || saved() != "145" {
		t.Errorf("a hue = %v, saved %q; want it kept", err, saved())
	}
	if err := h.SetProjectColor("main", "violet"); err != nil {
		t.Fatal(err)
	}
	if err := h.SetProjectColor("main", "red"); err == nil || saved() != "violet" {
		t.Errorf("an unknown colour = %v, saved %q; want it refused", err, saved())
	}
	if err := h.SetProjectColor("nope", "teal"); err == nil {
		t.Error("a project the config does not hold took a colour")
	}
}
