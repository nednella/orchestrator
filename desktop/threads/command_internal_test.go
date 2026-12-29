package threads

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nednella/orchestrator/internal/agent/claude"
	"github.com/nednella/orchestrator/internal/agents"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/project"
	"github.com/nednella/orchestrator/internal/prompts"
	"github.com/nednella/orchestrator/internal/thread"
)

type fakeBrowsers struct{ ready bool }

func (f fakeBrowsers) AgentReady() bool                          { return f.ready }
func (f fakeBrowsers) AgentEnv(string, string) ([]string, error) { return nil, nil }
func (f fakeBrowsers) Has(string) bool                           { return false }
func (f fakeBrowsers) Close(context.Context, string)             {}
func (f fakeBrowsers) Forget(context.Context, string)            {}
func (f fakeBrowsers) PIDs() []int                               { return nil }
func (f fakeBrowsers) AgentDaemon(string) (int, time.Time)       { return 0, time.Time{} }

// commandFor is the argv claude starts with.
func (s *Threads) commandFor(proj project.Project, model project.Model, conversation, brief, handover string, access thread.Access) []string {
	return claude.Provider{}.Command(launchFor("AskUserQuestion", model, conversation, brief, handover, access, "", s.hasBrowser(proj, brief), forkStart{}, "", 0, false))
}

// allowedTools is the --allowedTools value in argv, "" when there is none.
func allowedTools(argv []string) string {
	if i := slices.Index(argv, "--allowedTools"); i >= 0 {
		return argv[i+1]
	}
	return ""
}

func TestClaudeGetsTheBrowserToolsAndPrompt(t *testing.T) {
	t.Parallel()
	off := false
	tests := []struct {
		name    string
		proj    project.Project
		browser bool
		want    bool
	}{
		{"claude with a browser", project.Project{Name: "p"}, true, true},
		{"project turns it off", project.Project{Name: "p", Browser: &off}, true, false},
		{"no browser or agent-browser", project.Project{Name: "p"}, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &Threads{browsers: fakeBrowsers{tt.browser}}
			argv := s.commandFor(tt.proj, project.Model{}, "", "", "", thread.Supervised)
			if strings.Contains(allowedTools(argv), "Bash(agent-browser:*)") != tt.want {
				t.Fatalf("argv = %q", argv)
			}
			prompt := slices.Index(argv, "--append-system-prompt")
			if prompt < 0 {
				t.Fatalf("argv = %q", argv)
			}
			if !strings.HasPrefix(argv[prompt+1], prompts.Base("AskUserQuestion")) {
				t.Errorf("system prompt = %q", argv[prompt+1])
			}
			if strings.Contains(argv[prompt+1], prompts.Browser()) != tt.want {
				t.Errorf("system prompt = %q", argv[prompt+1])
			}
		})
	}
}

func TestCommandResumesAConversation(t *testing.T) {
	t.Parallel()
	s := &Threads{browsers: fakeBrowsers{}}
	argv := s.commandFor(project.Project{Name: "p"}, project.Model{}, "abc", "", "", thread.Supervised)
	if i := slices.Index(argv, "--resume"); i < 0 || argv[i+1] != "abc" {
		t.Errorf("argv = %q", argv)
	}
}

func TestConversationOfARunningAndAnEndedThread(t *testing.T) {
	t.Parallel()
	written := filepath.Join(t.TempDir(), "transcript.jsonl")
	if err := os.WriteFile(written, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Threads{
		records: map[string]thread.Record{"p/1": {Conversation: "live", Transcript: written}, "p/4": {Conversation: "unwritten", Transcript: written + ".none"}, "p/5": {Conversation: "no file"}},
		ended:   map[string]*endedThread{"p/2": {rec: thread.Record{Conversation: "gone", Transcript: written}}},
	}
	if got := s.conversationOf("p/1"); got != "live" {
		t.Errorf("running: %q", got)
	}
	if got := s.conversationOf("p/2"); got != "gone" {
		t.Errorf("ended: %q", got)
	}
	if got := s.conversationOf("p/3"); got != "" {
		t.Errorf("unknown: %q", got)
	}
	if got := s.conversationOf("p/4"); got != "" {
		t.Errorf("no transcript: %q", got)
	}
	if got := s.conversationOf("p/5"); got != "no file" {
		t.Errorf("an agent that names no file: %q", got)
	}
}

func writeChatLog(t *testing.T, s *Threads, id string, events []chat.Event) {
	t.Helper()
	name, err := thread.ParseName(id)
	if err != nil {
		t.Fatal(err)
	}
	chatLog, err := chat.OpenLog(s.chatLogPath(name))
	if err != nil {
		t.Fatal(err)
	}
	defer chatLog.Close()
	for _, e := range events {
		if _, err := chatLog.Append(e); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTheConversationIsTheOneTheLogNamesLast(t *testing.T) {
	t.Parallel()
	start, copied := chat.Event{Kind: chat.KindStart}, chat.Event{Kind: chat.KindInit, ID: "the source's"}
	begun, edited := chat.Event{Kind: chat.KindInit, ID: "begun"}, chat.Event{Kind: chat.KindRewind, ID: "m1", Conversation: "edited"}
	for _, tt := range []struct {
		name     string
		log      []chat.Event
		observed int64
		want     string
	}{
		{"nothing new", []chat.Event{start, begun}, 2, "held"},
		{"a session", []chat.Event{start, begun}, 1, "begun"},
		{"an edit", []chat.Event{start, begun, edited}, 2, "edited"},
		{"an edit in the same conversation", []chat.Event{start, {Kind: chat.KindRewind, ID: "m1"}}, 1, "held"},
		{"a fork before its first session", []chat.Event{copied, edited, start}, 0, "held"},
		{"a fork", []chat.Event{copied, start, begun}, 0, "begun"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			const id = "p/aaaaaaaa"
			s := &Threads{localDir: t.TempDir(), agents: agents.New(nil, nil), ended: map[string]*endedThread{id: {rec: thread.Record{Conversation: "held", Observed: tt.observed, Identity: thread.Identity{Provider: "agy"}}}}}
			writeChatLog(t, s, id, tt.log)
			if got := s.conversationOf(id); got != tt.want || s.ended[id].rec.Conversation != tt.want {
				t.Errorf("conversation = %q, kept %q, want %q", got, s.ended[id].rec.Conversation, tt.want)
			}
		})
	}
}

func TestTheConversationIsOfTheAgentWhoseRunBeganIt(t *testing.T) {
	t.Parallel()
	claudes, agys, older := chat.Event{Kind: chat.KindStart, Provider: "claude"}, chat.Event{Kind: chat.KindStart, Provider: "agy"}, chat.Event{Kind: chat.KindStart}
	copied := chat.Event{Kind: chat.KindStart, Provider: "claude", Copied: true}
	first, begun := chat.Event{Kind: chat.KindInit, ID: "first", Origin: "/work"}, chat.Event{Kind: chat.KindInit, ID: "begun", Origin: "/work"}
	for _, tt := range []struct {
		name     string
		log      []chat.Event
		observed int64
		provider string // the agent the record names
		claudes  bool   // the conversation is claude's, which writes a transcript
	}{
		{"nothing read yet", []chat.Event{agys, begun}, 0, "", false},
		{"only the start read", []chat.Event{agys, begun}, 1, "", false},
		{"after a change of agent", []chat.Event{claudes, first, agys, begun}, 2, "claude", false},
		{"after a change back to claude", []chat.Event{agys, first, claudes, begun}, 2, "agy", true},
		{"a fork of a thread that changed its agent", []chat.Event{copied, first, agys, begun}, 0, "", false},
		{"a log from before the start named the agent", []chat.Event{older, begun}, 0, "", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			const id = "p/aaaaaaaa"
			registry := agents.New(nil, []string{"CLAUDE_CONFIG_DIR=" + t.TempDir()})
			s := &Threads{localDir: t.TempDir(), agents: registry, ended: map[string]*endedThread{id: {rec: thread.Record{Observed: tt.observed, Identity: thread.Identity{Provider: tt.provider}}}}}
			writeChatLog(t, s, id, tt.log)
			transcript := ""
			if tt.claudes {
				transcript = registry.Default().Transcript(begun.Origin, begun.ID)
				if err := os.MkdirAll(filepath.Dir(transcript), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(transcript, nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if got := s.conversationOf(id); got != "begun" || s.ended[id].rec.Transcript != transcript {
				t.Errorf("conversation = %q in %q, want begun in %q", got, s.ended[id].rec.Transcript, transcript)
			}
		})
	}
}

func TestCommandGivesABriefedThreadOnlyTheBrief(t *testing.T) {
	t.Parallel()
	s := &Threads{browsers: fakeBrowsers{ready: true}}
	argv := s.commandFor(project.Project{Name: "p"}, project.Model{}, "", "set it up", "", thread.Supervised)
	if i := slices.Index(argv, "--append-system-prompt"); i < 0 || argv[i+1] != "set it up" || strings.Contains(allowedTools(argv), "agent-browser") {
		t.Errorf("argv = %q", argv)
	}
}

func TestHostedRefusesASocketPathTooLong(t *testing.T) {
	t.Parallel()
	name := thread.Name{Project: "p", Token: thread.NewToken()}
	fits := &Threads{stateDir: "/" + strings.Repeat("s", 73), agents: agents.Registry{}}
	if got := len(fits.hostSocket(name)); got != 103 {
		t.Fatalf("socket path is %d bytes, want 103", got)
	}
	long := &Threads{stateDir: filepath.Join(t.TempDir(), strings.Repeat("s", 100)), agents: agents.Registry{}}
	_, err := long.hosted(name, "claude", "", []string{"claude"}, false, nil)
	if err == nil || !strings.HasPrefix(err.Error(), "the thread socket path is too long: ") {
		t.Errorf("err = %v", err)
	}
	if _, statErr := os.Stat(long.stateDir); !os.IsNotExist(statErr) {
		t.Errorf("the refused thread made its folder: %v", statErr)
	}
}

func TestCommandEndsATasksPromptWithTheHandover(t *testing.T) {
	t.Parallel()
	s := &Threads{browsers: fakeBrowsers{}}
	argv := s.commandFor(project.Project{Name: "p"}, project.Model{}, "", "", "the patch is in /tmp/x", thread.Supervised)
	want := prompts.Base("AskUserQuestion") + "\n\n" + prompts.GitHub() + "\n\n" + prompts.Handover("the patch is in /tmp/x")
	if i := slices.Index(argv, "--append-system-prompt"); i < 0 || argv[i+1] != want {
		t.Errorf("argv = %q", argv)
	}
}

func TestCommandStartsAReadThreadInPlanModeWithTheBrowser(t *testing.T) {
	t.Parallel()
	s := &Threads{browsers: fakeBrowsers{ready: true}}
	argv := s.commandFor(project.Project{Name: "p", Dir: "/work/p"}, project.Model{}, "", "", "", thread.Read)
	if i := slices.Index(argv, "--permission-mode"); i < 0 || argv[i+1] != "plan" {
		t.Errorf("no plan mode: %q", argv)
	}
	const tools = "Bash(gh issue create:*),Bash(gh issue comment:*),Bash(gh issue edit:*),Bash(agent-browser:*)"
	if got := allowedTools(argv); got != tools {
		t.Errorf("allowed tools = %q", got)
	}
	want := prompts.Base("AskUserQuestion") + "\n\n" + prompts.GitHub() + "\n\n" + prompts.Read() + "\n\n" + prompts.Browser()
	if i := slices.Index(argv, "--append-system-prompt"); i < 0 || argv[i+1] != want {
		t.Errorf("system prompt = %q", argv)
	}

	write := s.commandFor(project.Project{Name: "p", Dir: "/work/p"}, project.Model{}, "", "", "", thread.Supervised)
	if i := slices.Index(write, "--permission-mode"); i < 0 || write[i+1] != "default" || allowedTools(write) != tools {
		t.Errorf("a Supervised thread: %q", write)
	}
}

func TestLaunchForTellsAThreadOnATemporaryBranch(t *testing.T) {
	t.Parallel()
	for _, tempBranch := range []bool{true, false} {
		argv := claude.Provider{}.Command(launchFor("AskUserQuestion", project.Model{}, "", "", "", thread.Supervised, "", false, forkStart{}, "", 0, tempBranch))
		i := slices.Index(argv, "--append-system-prompt")
		if i < 0 {
			t.Fatalf("argv = %q", argv)
		}
		if got := strings.Contains(argv[i+1], prompts.TempBranch()); got != tempBranch {
			t.Errorf("tempBranch %v: the prompt holds the temporary branch text = %v", tempBranch, got)
		}
	}
}
