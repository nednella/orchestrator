package chat

import (
	"context"
	"encoding/json"
	"github.com/nednella/orchestrator/internal/host"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nednella/orchestrator/desktop/threads"
	chatlog "github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/thread"
)

func TestToolSummaryMatchesPending(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, tool, input, want string
	}{
		{"a command", "Bash", `{"command":"go test ./...\ngo vet ./...","description":"run the tests"}`, "go test ./..."},
		{"a file", "Read", `{"file_path":"/repo/main.go","limit":20}`, "/repo/main.go"},
		{"a URL", "WebFetch", `{"url":"https://example.com/docs","prompt":"read it"}`, "https://example.com/docs"},
		{"a question", "AskUserQuestion", `{"questions":[{"question":"Which one?"},{"question":"Why?"}]}`, "Which one?"},
		{"a plan", "ExitPlanMode", `{"plan":"\n  Add made.txt\nThen test"}`, "Add made.txt"},
		{"no field it knows", "mcp__orchestrator__threads", `{"project":"all"}`, ""},
		{"input that is not JSON", "Bash", `not json`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := json.RawMessage(tt.input)
			got := chatlog.ToolSummary(tt.tool, input)
			if got != tt.want {
				t.Errorf("ToolSummary = %q, want %q", got, tt.want)
			}
			p := pendingOf("main/aaaaaaaa", chatlog.Event{Kind: chatlog.KindApproval, ID: "r1", Tool: tt.tool, Input: input})
			if p.Summary != got {
				t.Errorf("pendingOf's summary = %q, ToolSummary's %q", p.Summary, got)
			}
			if string(p.Input) != tt.input {
				t.Errorf("pendingOf's input = %s, want the approval's %s", p.Input, tt.input)
			}
		})
	}
}

func TestPendingInputIsCapped(t *testing.T) {
	t.Parallel()
	inputOf := func(size int) json.RawMessage {
		frame := `{"file_path":"a.go","content":""}`
		return json.RawMessage(strings.Replace(frame, `""`, `"`+strings.Repeat("a", size-len(frame))+`"`, 1))
	}
	tests := []struct {
		name  string
		input json.RawMessage
		kept  bool
	}{
		{"at the cap", inputOf(maxPendingInput), true},
		{"one byte over", inputOf(maxPendingInput + 1), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := pendingOf("main/aaaaaaaa", chatlog.Event{Kind: chatlog.KindApproval, ID: "r1", Tool: "Write", Input: tt.input})
			if tt.kept && (string(p.Input) != string(tt.input) || p.InputTooLarge) {
				t.Errorf("pending carries %d bytes of input, too large %v; want all %d, not too large", len(p.Input), p.InputTooLarge, len(tt.input))
			}
			if !tt.kept && (p.Input != nil || !p.InputTooLarge) {
				t.Errorf("pending carries %d bytes of input, too large %v; want none, too large", len(p.Input), p.InputTooLarge)
			}
			if p.Summary != "a.go" {
				t.Errorf("summary = %q, want the file either way", p.Summary)
			}
		})
	}
}

func TestPendingCarriesWhatStandsBesideTheCall(t *testing.T) {
	t.Parallel()
	input := json.RawMessage(`{"command":"ls","approval_notes":["Safe"]}`)
	p := pendingOf("main/aaaaaaaa", chatlog.Event{Kind: chatlog.KindApproval, ID: "r1", Tool: "Bash", Input: input, Notes: []string{"Runs outside the sandbox"}, Text: "To look"})
	if !slices.Equal(p.Notes, []string{"Runs outside the sandbox"}) || p.Reason != "To look" {
		t.Errorf("pending = %+v", p)
	}
	// An older host tells none, and nothing in the input counts as one.
	if p := pendingOf("main/aaaaaaaa", chatlog.Event{Kind: chatlog.KindApproval, ID: "r1", Tool: "Bash", Input: input}); p.Notes == nil || len(p.Notes) > 0 || p.Reason != "" {
		t.Errorf("pending = %+v, want no note and no null", p)
	}
}

// modeThread is a live thread whose AccessChanged calls are kept.
type modeThread struct {
	chat  threads.Chat
	modes chan string
}

func (m modeThread) ChatOf(string) (threads.Chat, error)          { return m.chat, nil }
func (m modeThread) Chats() []threads.Chat                        { return []threads.Chat{m.chat} }
func (m modeThread) Observe(string, ...thread.Event)              {}
func (m modeThread) TranscriptPath(string, string, string) string { return "" }
func (m modeThread) BackgroundChanged(string, threads.Background) {}
func (m modeThread) AccessChanged(_, mode string, _ bool)         { m.modes <- mode }
func (m modeThread) FlagRefused(string, string)                   {}
func (m modeThread) NextTurn(string)                              {}
func (m modeThread) Wake(string) (threads.Chat, error)            { return m.chat, nil }
func (modeThread) SessionOpens(string) error                      { return nil }
func (modeThread) AwaitChange(context.Context, string)            {}
func (m modeThread) FilesRewind(string) (string, bool, string)    { return "", true, "" }
func (m modeThread) Title(string) string                          { return "" }
func (m modeThread) StartSideChat(string) (threads.Thread, error) { return threads.Thread{}, nil }
func (m modeThread) DeleteSideChat(string, bool) error            { return nil }
func (m modeThread) NameSideChat(string, string) error            { return nil }
func (m modeThread) SideChatsOf(string) []string                  { return nil }
func (m modeThread) QueueDuringStart(string, host.Message) bool   { return false }
func (m modeThread) Starts(string) bool                           { return false }

func TestFollowerHandsOnTheLogsModeOnlyOfAHostThatListens(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name      string
		listening bool
	}{
		{"a host that listens", true},
		{"a host that does not", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir, err := os.MkdirTemp("", "orc")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(dir) })
			logPath, socket := filepath.Join(dir, "chat.jsonl"), filepath.Join(dir, "host.sock")
			l, err := chatlog.OpenLog(logPath)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range []chatlog.Event{{Kind: chatlog.KindStart}, {Kind: chatlog.KindMode, Text: "plan"}} {
				if _, err := l.Append(e); err != nil {
					t.Fatal(err)
				}
			}
			l.Close()
			if tt.listening {
				ln, err := net.Listen("unix", socket)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { ln.Close() })
				go func() {
					for {
						conn, err := ln.Accept()
						if err != nil {
							return
						}
						conn.Close()
					}
				}()
			}
			thread := modeThread{chat: threads.Chat{ID: "main/abcdefgh", Project: "main", Log: logPath, Socket: socket, Live: true}, modes: make(chan string, 4)}
			chats := New(thread, t.TempDir(), "claude", func(string, any) {})
			chats.hostWait = 300 * time.Millisecond
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			chats.Start(ctx)
			select {
			case mode := <-thread.modes:
				if !tt.listening {
					t.Errorf("the mode %q of a log whose host does not listen was handed on", mode)
				}
			case <-time.After(2 * time.Second):
				if tt.listening {
					t.Error("the mode of the log was not handed on")
				}
			}
		})
	}
}

// slowObserver is a live thread whose Observe is still folding an event when the chat service is told to stop.
type slowObserver struct {
	modeThread
	entered  chan struct{}
	release  chan struct{}
	finished atomic.Bool
}

func (s *slowObserver) Observe(string, ...thread.Event) {
	close(s.entered)
	<-s.release
	s.finished.Store(true)
}

func TestStopReturnsOnlyOnceNoFollowerIsFoldingAnEvent(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "chat.jsonl")
	l, err := chatlog.OpenLog(logPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []chatlog.Event{{Kind: chatlog.KindStart}, {Kind: chatlog.KindUser, Text: "go"}} {
		if _, err := l.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	l.Close()
	obs := &slowObserver{entered: make(chan struct{}), release: make(chan struct{})}
	obs.chat = threads.Chat{ID: "main/abcdefgh", Project: "main", Log: logPath, Socket: filepath.Join(dir, "none.sock"), Live: true}
	chats := New(obs, t.TempDir(), "claude", func(string, any) {})
	chats.hostWait = time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	chats.Start(ctx)
	<-obs.entered
	cancel()
	stopped := make(chan struct{})
	go func() {
		chats.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
		t.Fatal("Stop returned while a follower was still folding an event")
	case <-time.After(50 * time.Millisecond):
	}
	close(obs.release)
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("Stop did not return once the follower finished")
	}
	if !obs.finished.Load() {
		t.Error("Stop returned before the fold finished")
	}
}
