package claude

import (
	"context"
	"errors"
	"io"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/thread"
)

// quietHost takes what a connection tells and keeps none of it.
type quietHost struct{}

func (quietHost) Event(chat.Event)  {}
func (quietHost) Taken(string)      {}
func (quietHost) Joins(string) bool { return true }
func (quietHost) Dropped([]string)  {}
func (quietHost) Ended()            {}

// answers keeps each answer a done got.
type answers struct {
	mu  sync.Mutex
	got []string
}

func (a *answers) done(err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err == nil {
		err = errors.New("done")
	}
	a.got = append(a.got, err.Error())
}

func (a *answers) all() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.got)
}

// connect runs the shell script as claude. The connect writes the first line the script reads, the initialize request.
func connect(t *testing.T, script string) (conn agent.Connection, exited <-chan struct{}) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	conn, err := Provider{}.Connect(ctx, agent.Start{Dir: t.TempDir(), Argv: []string{"/bin/sh", "-c", script}, Echo: io.Discard, StopGrace: time.Second}, quietHost{})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		conn.Wait()
		close(done)
	}()
	return conn, done
}

func TestARequestIsAnsweredOnceByItsReplyOrByTheExit(t *testing.T) {
	t.Parallel()
	const reply = `echo '{"type":"control_response","response":{"subtype":"success","request_id":"orc-2","response":{"mode":"plan"}}}'; `
	for name, tt := range map[string]struct{ script, want string }{
		"a reply, then the exit":   {"read a; read b; " + reply + "exit 0", "done"},
		"an exit without a reply":  {"read a; read b; echo '{}'; exit 0", "claude has exited"},
		"an exit without any line": {"read a; read b; exit 1", "claude has exited"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			conn, exited := connect(t, tt.script)
			var first, late answers
			if err := conn.SetAccess(thread.Read, first.done); err != nil {
				t.Fatalf("SetAccess = %v, want the request written", err)
			}
			<-exited
			if got := first.all(); !slices.Equal(got, []string{tt.want}) {
				t.Errorf("done got %q, want %q once", got, tt.want)
			}
			if err := conn.SetAccess(thread.Read, late.done); err == nil || len(late.all()) != 0 {
				t.Errorf("SetAccess after the exit = %v with done called %d times, want an error alone", err, len(late.all()))
			}
		})
	}
}

func TestARequestThatIsNotWrittenIsNeverAnswered(t *testing.T) {
	t.Parallel()
	conn, exited := connect(t, `read a; echo '{}'; read b`)
	for !conn.Answered() {
		time.Sleep(5 * time.Millisecond)
	}
	// The write fails here and not because claude closed its stdin: a process that another test starts has a copy of
	// that pipe until its exec, and the pipe takes a write as long as a copy is open.
	c := conn.(*connection)
	c.writeMu.Lock()
	stdin := c.stdin
	c.stdin = writerFunc(func([]byte) (int, error) { return 0, syscall.EPIPE })
	c.writeMu.Unlock()
	var a answers
	if err := conn.SetAccess(thread.Read, a.done); !errors.Is(err, syscall.EPIPE) {
		t.Errorf("SetAccess = %v, want the error of the write", err)
	}
	stdin.(io.Closer).Close()
	<-exited
	if got := a.all(); len(got) != 0 {
		t.Errorf("done got %q after an error", got)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestAnExitDuringAFailedWriteAnswersTheRequest(t *testing.T) {
	c := &connection{replies: map[string]func(chat.Event){}}
	c.spoke.Store(true)
	c.stdin = writerFunc(func([]byte) (int, error) {
		c.end()
		return 0, io.ErrClosedPipe
	})
	var a answers
	if err := c.SetAccess(thread.Read, a.done); err != nil {
		t.Errorf("SetAccess = %v, though done was called", err)
	}
	if got := a.all(); !slices.Equal(got, []string{"claude has exited"}) {
		t.Errorf("done got %q, want the exit once", got)
	}
}

func TestUnknownRequest(t *testing.T) {
	for _, tt := range []struct {
		text string
		want bool
	}{
		{"Unsupported control request subtype: get_usage", true},
		{"Claude does not handle control_request subtype get_usage", true},
		{"get_usage is not supported in this context", true},
		{"rate limited", false},
		{"", false},
	} {
		if got := UnknownRequest(tt.text); got != tt.want {
			t.Errorf("UnknownRequest(%q) = %v, want %v", tt.text, got, tt.want)
		}
	}
}
