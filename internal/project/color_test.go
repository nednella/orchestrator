package project

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func first(int) int { return 0 }

func TestTileColorIgnoresAnUnknownColor(t *testing.T) {
	for color, want := range map[string]string{"violet": "violet", "0": "0", "145": "145", "007": "7", "359": "359"} {
		if got := (Project{Color: color}).TileColor(); got != want {
			t.Errorf("TileColor of %q = %q, want %q", color, got, want)
		}
	}
	for _, bad := range []string{"", "red", "#f47db9", "Violet", "360", "-1", "1.5"} {
		if got := (Project{Color: bad}).TileColor(); got != "" {
			t.Errorf("TileColor of %q = %q, want unset", bad, got)
		}
	}
}

func TestFreeColorSkipsTheColorsOfOtherProjects(t *testing.T) {
	cfg := Config{Projects: []Project{{Color: "teal"}, {Color: "cyan"}, {}}}
	if got := cfg.FreeColor(2, "", first); got != "sky" {
		t.Errorf("FreeColor = %q, want sky, the first colour no other project uses", got)
	}
	if got := cfg.FreeColor(0, "", first); got != "teal" {
		t.Errorf("FreeColor of the teal project = %q, want its own colour, which no other project uses", got)
	}
	if got := cfg.FreeColor(0, "teal", first); got != "sky" {
		t.Errorf("FreeColor avoiding teal = %q, want sky", got)
	}
	var seen []int
	cfg.FreeColor(2, "", func(n int) int { seen = append(seen, n); return n - 1 })
	if !slices.Equal(seen, []int{len(Colors) - 2}) {
		t.Errorf("pick was asked for %v, want one pick among the %d free colours", seen, len(Colors)-2)
	}
}

func TestFreeColorTakesAnyColorWhenEveryOneIsUsed(t *testing.T) {
	var cfg Config
	for _, color := range Colors {
		cfg.Projects = append(cfg.Projects, Project{Color: color})
	}
	cfg.Projects = append(cfg.Projects, Project{})
	if got := cfg.FreeColor(len(Colors), "", first); got != Colors[0] {
		t.Errorf("FreeColor = %q, want %q", got, Colors[0])
	}
	if got := cfg.FreeColor(0, Colors[0], first); got != Colors[1] {
		t.Errorf("FreeColor avoiding %q = %q, want %q", Colors[0], got, Colors[1])
	}
}

func TestAssignColors(t *testing.T) {
	here, there := t.TempDir(), filepath.Join(t.TempDir(), "elsewhere")
	cfg := Config{Projects: []Project{
		{Name: "set", Dir: here, Color: "teal"},
		{Name: "unset", Dir: here},
		{Name: "unknown", Dir: here, Color: "red"},
		{Name: "other mac", Dir: there},
		{Name: "second unset", Dir: here},
	}}
	shared := cfg.Projects
	if !cfg.AssignColors(first) {
		t.Fatal("AssignColors gave no colour")
	}
	var got []string
	for _, p := range cfg.Projects {
		got = append(got, p.Color)
	}
	if want := []string{"teal", "cyan", "sky", "", "blue"}; !slices.Equal(got, want) {
		t.Errorf("colours = %v, want %v", got, want)
	}
	if shared[1].Color != "" {
		t.Errorf("AssignColors changed the slice it was given: %+v", shared)
	}
	if cfg.AssignColors(first) {
		t.Error("a second AssignColors gave a colour")
	}
}

func TestColorIsSavedBesideTheProjectsKeys(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(t.TempDir(), "config.yaml")
	original := "projects:\n  # the main one\n  - name: api\n    directory: " + dir + " # work\n    color: nope\n  - {name: web, directory: " + dir + "}\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Projects[0].Color != "nope" || cfg.Projects[0].TileColor() != "" {
		t.Fatalf("an unknown colour = %q, %q; want it read as written and taken as unset", cfg.Projects[0].Color, cfg.Projects[0].TileColor())
	}
	cfg.AssignColors(first)
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	for _, want := range []string{"# the main one", "# work", "color: teal", "color: cyan"} {
		if !strings.Contains(string(got), want) {
			t.Errorf("the saved file lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(string(got), "nope") {
		t.Errorf("the unknown colour stayed:\n%s", got)
	}
	reloaded, err := Load(path)
	if err != nil || reloaded.Projects[0].Color != "teal" || reloaded.Projects[1].Color != "cyan" {
		t.Errorf("reload = %+v, %v", reloaded, err)
	}
}
