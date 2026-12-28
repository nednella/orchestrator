package chat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	chatlog "github.com/nednella/orchestrator/internal/chat"
)

func commandsAt(at int64, names ...string) chatlog.Event {
	var list []Command
	for _, n := range names {
		list = append(list, Command{Name: n, Description: n + " it"})
	}
	input, _ := json.Marshal(list)
	return chatlog.Event{At: at, Kind: chatlog.KindCommands, Input: input}
}

func names(t *testing.T, c *commandLists, project string) []string {
	t.Helper()
	list, err := c.list(project, "claude")
	if err != nil {
		t.Fatal(err)
	}
	if list == nil {
		t.Fatal("list is nil, want a list")
	}
	var out []string
	for _, cmd := range list {
		out = append(out, cmd.Name)
	}
	return out
}

func TestCommandListsKeepTheLatestPerProject(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	c := newCommandLists(dir, "claude")
	if got := names(t, c, "main"); len(got) != 0 {
		t.Errorf("before any thread = %q, want none", got)
	}

	c.keep("main", "claude", commandsAt(2000, "review", "init"))
	c.keep("main", "claude", commandsAt(1000, "old"))
	c.keep("other", "claude", commandsAt(500, "deploy"))
	if got := names(t, c, "main"); !slices.Equal(got, []string{"review", "init"}) {
		t.Errorf("main = %q, want the list reported last, not the older one read after it", got)
	}
	if got := names(t, c, "other"); !slices.Equal(got, []string{"deploy"}) {
		t.Errorf("other = %q, want its own list", got)
	}

	reopened := newCommandLists(dir, "claude")
	reopened.keep("main", "claude", commandsAt(1500, "older"))
	if got := names(t, reopened, "main"); !slices.Equal(got, []string{"review", "init"}) {
		t.Errorf("after a restart main = %q, want the saved later list kept", got)
	}
	reopened.keep("main", "claude", commandsAt(3000, "compact"))
	if got := names(t, reopened, "main"); !slices.Equal(got, []string{"compact"}) {
		t.Errorf("main = %q, want a newer list to replace it", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "main", "commands.json")); err != nil {
		t.Errorf("the list is not in the project's folder: %v", err)
	}
}

func TestProjectCommandsNeedsAKnownProject(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	svc := NewService(New(folderThread(dir), dir, "claude", func(string, any) {}), nil, func(key string) string {
		if key == "main" {
			return dir
		}
		return ""
	}, nil)
	got, err := svc.ProjectCommands("main", "claude")
	if err != nil || got == nil || len(got) != 0 {
		t.Errorf("ProjectCommands(main) = %v, %v; want an empty list", got, err)
	}
	if _, err := svc.ProjectCommands("../main", "claude"); err == nil {
		t.Error("ProjectCommands of a project that is not configured gave no error")
	}
}

func TestTheSameCommandListIsNotWrittenAgain(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	c := newCommandLists(dir, "claude")
	c.keep("main", "claude", commandsAt(1000, "review"))
	path := filepath.Join(dir, "main", "commands.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	c.keep("main", "claude", commandsAt(2000, "review"))
	c.keep("main", "claude", commandsAt(1500, "older"))
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Errorf("the file = %s, want it untouched: %s", after, before)
	}
	if got := names(t, c, "main"); !slices.Equal(got, []string{"review"}) {
		t.Errorf("main = %q, want the list reported at 2000 to outrank the one at 1500", got)
	}
}

func TestEachAgentHasItsOwnCommands(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	c := newCommandLists(dir, "claude")
	c.keep("main", "claude", commandsAt(1000, "review"))
	c.keep("main", "agy", commandsAt(2000, "goal"))
	c.keep("main", "claude", commandsAt(1500, "review", "init"))
	for _, lists := range []*commandLists{c, newCommandLists(dir, "claude")} {
		if got := names(t, lists, "main"); !slices.Equal(got, []string{"review", "init"}) {
			t.Errorf("claude's = %q", got)
		}
		if got, err := lists.list("main", "agy"); err != nil || len(got) != 1 || got[0].Name != "goal" {
			t.Errorf("agy's = %v, %v", got, err)
		}
	}
}

func TestAListSavedBeforeItWasKeptPerAgentIsTheDefaultAgents(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "main", "commands.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"at":5000,"commands":[{"name":"old","description":"","argumentHint":""}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c := newCommandLists(dir, "claude")
	if got := names(t, c, "main"); !slices.Equal(got, []string{"old"}) {
		t.Errorf("claude's = %q, want the saved list", got)
	}
	if got, err := c.list("main", "agy"); err != nil || len(got) != 0 {
		t.Errorf("agy's = %v, %v, want none", got, err)
	}

	c.keep("main", "agy", commandsAt(6000, "goal"))
	if got := names(t, newCommandLists(dir, "claude"), "main"); !slices.Equal(got, []string{"old"}) {
		t.Errorf("claude's = %q after another agent's list was saved, want it kept", got)
	}
	c.keep("main", "claude", commandsAt(7000, "review"))
	if got := names(t, newCommandLists(dir, "claude"), "main"); !slices.Equal(got, []string{"review"}) {
		t.Errorf("claude's = %q, want the list a thread reported since", got)
	}
}
