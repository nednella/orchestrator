package auth

import (
	"bufio"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nednella/orchestrator/internal/agent/claude"
)

const (
	loggedIn  = `{"loggedIn": true, "authMethod": "claude.ai", "email": "me@example.com", "subscriptionType": "max"}`
	loggedOut = `{"loggedIn": false, "authMethod": "none", "apiProvider": "firstParty"}`
	pageURL   = "https://claude.com/cai/oauth/authorize?code=true&client_id=abc&state=xyz"
	osc8      = "\x1b]8;;" + pageURL + "\x07" + pageURL + "\x1b]8;;\x07"
	intro     = "Opening browser to sign in…\nIf the browser didn't open, visit:\n"
	prompt    = "\nPaste code here if prompted > "
)

// fakeProc is a running `claude auth login`: the test writes its output and decides how it exits.
type fakeProc struct {
	out   *io.PipeWriter
	lines chan string
	exit  chan error
	done  chan struct{}
	err   error
}

func (p *fakeProc) print(s string) {
	if _, err := io.WriteString(p.out, s); err != nil {
		panic(err)
	}
}

// fakeClaude is a Starter that acts as claude: `auth status` prints status and exits with statusExit; `auth login`
// starts a fakeProc; `auth logout` exits at once.
type fakeClaude struct {
	status     string
	statusExit error

	mu    sync.Mutex
	argvs [][]string
	procs chan *fakeProc
}

func newFakeClaude(status string) *fakeClaude {
	return &fakeClaude{status: status, procs: make(chan *fakeProc, 4)}
}

type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }

func (f *fakeClaude) start(ctx context.Context, dir string, argv []string) (io.WriteCloser, io.Reader, func() error, error) {
	f.mu.Lock()
	f.argvs = append(f.argvs, argv)
	status, statusExit := f.status, f.statusExit
	f.mu.Unlock()
	if len(argv) < 3 || argv[0] != "claude" || argv[1] != "auth" {
		return nil, nil, nil, errors.New("unexpected command")
	}
	switch argv[2] {
	case "status":
		return nopCloser{io.Discard}, strings.NewReader(status), func() error { return statusExit }, nil
	case "logout":
		return nopCloser{io.Discard}, strings.NewReader(""), func() error { return nil }, nil
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	p := &fakeProc{out: outW, lines: make(chan string, 8), exit: make(chan error, 1), done: make(chan struct{})}
	go func() {
		sc := bufio.NewScanner(inR)
		for sc.Scan() {
			p.lines <- sc.Text()
		}
	}()
	go func() {
		defer close(p.done)
		select {
		case p.err = <-p.exit:
		case <-ctx.Done():
			p.err = errors.New("claude: signal: killed")
		}
		outW.Close()
	}()
	f.procs <- p
	return inW, outR, func() error { <-p.done; return p.err }, nil
}

func (f *fakeClaude) proc(t *testing.T) *fakeProc {
	t.Helper()
	select {
	case p := <-f.procs:
		return p
	case <-time.After(5 * time.Second):
		t.Fatal("no sign-in started")
		return nil
	}
}

type harness struct {
	*Service
	claude *fakeClaude
	events chan Progress
	cancel context.CancelFunc
}

func newHarness(t *testing.T, status string) *harness {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	h := &harness{claude: newFakeClaude(status), events: make(chan Progress, 16), cancel: cancel}
	h.Service = NewService(h.claude.start, func(name string, payload any) {
		if name != "auth:login" {
			t.Errorf("event %q, want auth:login", name)
		}
		h.events <- payload.(Progress)
	}, func() context.Context { return ctx })
	return h
}

func (h *harness) next(t *testing.T) Progress {
	t.Helper()
	select {
	case e := <-h.events:
		return e
	case <-time.After(5 * time.Second):
		t.Fatal("no auth:login event")
		return Progress{}
	}
}

func (h *harness) none(t *testing.T) {
	t.Helper()
	select {
	case e := <-h.events:
		t.Fatalf("unexpected event %+v", e)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestLoginURL(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   string
	}{
		{"an OSC 8 link", intro + osc8 + prompt, pageURL},
		{"a plain address", intro + pageURL + prompt, pageURL},
		{"only the link's address names it", "visit:\n\x1b]8;;" + pageURL + "\x07click here\x1b]8;;\x07\n", pageURL},
		{"a link ended with ST", "\x1b]8;;" + pageURL + "\x1b\\" + pageURL + "\x1b]8;;\x1b\\\n", pageURL},
		{"colour codes", "\x1b[1mvisit\x1b[0m " + pageURL + "\x1b[0m\n", pageURL},
		{"a subdomain", "https://platform.claude.com/login\n", "https://platform.claude.com/login"},
		{"a foreign address first", "docs at https://example.com/help\n" + pageURL + "\n", pageURL},
		{"a foreign address only", "https://example.com/claude.ai\n", ""},
		{"a look-alike host", "https://notclaude.ai/x\nhttps://claude.ai.evil.com/x\n", ""},
		{"no scheme of https", "http://claude.ai/x\n", ""},
		{"no address", intro, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := loginURL(tt.output); got != tt.want {
				t.Errorf("loginURL = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLoginSendsItsProgressAndEndsDone(t *testing.T) {
	h := newHarness(t, loggedIn)
	if err := h.Login(); err != nil {
		t.Fatal(err)
	}
	if got := h.next(t); got != (Progress{State: StateStarting}) {
		t.Fatalf("first event = %+v", got)
	}
	p := h.claude.proc(t)
	// The address arrives in two pieces.
	split := len(intro) + 20
	whole := intro + osc8 + prompt
	p.print(whole[:split])
	h.none(t)
	p.print(whole[split:])
	if got := h.next(t); got != (Progress{State: StateWaiting, URL: pageURL}) {
		t.Fatalf("second event = %+v", got)
	}
	p.print("more output\n")
	p.exit <- nil
	if got := h.next(t); got != (Progress{State: StateDone}) {
		t.Fatalf("last event = %+v", got)
	}
	h.none(t)
	if want := []string{"claude", "auth", "login", "--claudeai"}; !slices.Equal(h.claude.argvs[0], want) {
		t.Errorf("ran %q, want %q", h.claude.argvs[0], want)
	}
}

func TestLoginFails(t *testing.T) {
	refused := "Couldn't log in: That code wasn't accepted. It may be incomplete, expired, already used, or from an earlier sign-in attempt. Sign in again to get a new code."
	tests := []struct {
		name   string
		exit   error
		status string
		want   string
	}{
		{"what it said on stderr", &claude.ExitError{Command: "claude", Err: errors.New("exit status 1"), Stderr: refused}, loggedOut, refused},
		{"nothing on stderr", &claude.ExitError{Command: "claude", Err: errors.New("exit status 1")}, loggedOut, "The sign-in failed"},
		{"an error of another kind", errors.New("exit status 1"), loggedOut, "The sign-in failed"},
		{"an exit 0 that signed no one in", nil, loggedOut, "Claude did not sign you in"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, tt.status)
			if err := h.Login(); err != nil {
				t.Fatal(err)
			}
			h.next(t)
			p := h.claude.proc(t)
			p.print(intro + osc8 + prompt)
			p.exit <- tt.exit
			for {
				e := h.next(t)
				if e.State == StateWaiting {
					continue
				}
				if e.State != StateFailed || e.Error != tt.want {
					t.Fatalf("event = %+v, want failed with %q", e, tt.want)
				}
				break
			}
		})
	}
}

func TestSecondLoginReplacesTheFirst(t *testing.T) {
	h := newHarness(t, loggedIn)
	if err := h.Login(); err != nil {
		t.Fatal(err)
	}
	h.next(t)
	first := h.claude.proc(t)
	if err := h.Login(); err != nil {
		t.Fatalf("second Login = %v", err)
	}
	if got := h.next(t); got != (Progress{State: StateStarting}) {
		t.Fatalf("second Login's first event = %+v", got)
	}
	second := h.claude.proc(t)
	select {
	case <-first.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the first sign-in's process was not stopped")
	}
	h.none(t)
	if err := h.LoginCode("abc"); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-second.lines:
		if got != "abc" {
			t.Errorf("second sign-in read %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the second sign-in read nothing")
	}
	second.exit <- nil
	if got := h.next(t); got != (Progress{State: StateDone}) {
		t.Errorf("last event = %+v, want done", got)
	}
}

func TestLoginCodeIsWrittenToTheSignIn(t *testing.T) {
	h := newHarness(t, loggedIn)
	if err := h.LoginCode("abc"); err == nil || err.Error() != "No sign-in is running" {
		t.Errorf("code with no sign-in = %v", err)
	}
	if err := h.Login(); err != nil {
		t.Fatal(err)
	}
	p := h.claude.proc(t)
	tests := []struct {
		name string
		code string
		want string // what the sign-in reads; "" when the code is refused
	}{
		{"a code", "abc#def", "abc#def"},
		{"spaces around it", "  xyz \n", "xyz"},
		{"nothing", "", ""},
		{"only space", " \t ", ""},
		{"a line break inside", "abc\ndef", ""},
		{"a carriage return inside", "abc\rdef", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := h.LoginCode(tt.code)
			if tt.want == "" {
				if err == nil || err.Error() != "Paste the code the sign-in page shows" {
					t.Errorf("LoginCode(%q) = %v, want the refusal", tt.code, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-p.lines:
				if got != tt.want {
					t.Errorf("sign-in read %q, want %q", got, tt.want)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the sign-in read nothing")
			}
		})
	}
	select {
	case got := <-p.lines:
		t.Errorf("sign-in also read %q", got)
	default:
	}
}

func TestLoginCancelStopsTheSignIn(t *testing.T) {
	h := newHarness(t, loggedIn)
	if err := h.LoginCancel(); err != nil {
		t.Errorf("cancel with no sign-in = %v", err)
	}
	if err := h.Login(); err != nil {
		t.Fatal(err)
	}
	p := h.claude.proc(t)
	h.next(t)
	if err := h.LoginCancel(); err != nil {
		t.Fatal(err)
	}
	if got := h.next(t); got != (Progress{State: StateCancelled}) {
		t.Errorf("event = %+v, want cancelled", got)
	}
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
		t.Error("the sign-in's process was not stopped")
	}
	if err := h.Login(); err != nil {
		t.Errorf("Login after a cancel = %v", err)
	}
}

func TestLoginTimesOut(t *testing.T) {
	h := newHarness(t, loggedIn)
	h.timeout = 50 * time.Millisecond
	if err := h.Login(); err != nil {
		t.Fatal(err)
	}
	h.next(t)
	if got := h.next(t); got != (Progress{State: StateFailed, Error: "The sign-in timed out"}) {
		t.Errorf("event = %+v", got)
	}
	if err := h.Login(); err != nil {
		t.Errorf("Login after a timeout = %v", err)
	}
}

func TestLoginStopsWhenTheAppStops(t *testing.T) {
	h := newHarness(t, loggedIn)
	if err := h.Login(); err != nil {
		t.Fatal(err)
	}
	p := h.claude.proc(t)
	h.next(t)
	h.cancel()
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the sign-in's process was not stopped")
	}
	h.none(t)
}

func TestLoginThatCannotStart(t *testing.T) {
	h := newHarness(t, loggedIn)
	h.Service.start = func(context.Context, string, []string) (io.WriteCloser, io.Reader, func() error, error) {
		return nil, nil, nil, errors.New("claude not found")
	}
	if err := h.Login(); err == nil || err.Error() != "Could not start Claude's sign-in" {
		t.Errorf("Login = %v", err)
	}
	h.none(t)
	h.Service.start = h.claude.start
	if err := h.Login(); err != nil {
		t.Errorf("Login after a failed start = %v", err)
	}
}

func TestStatus(t *testing.T) {
	tests := []struct {
		name    string
		output  string
		exit    error
		want    Status
		wantErr bool
	}{
		{"signed in", loggedIn, nil, Status{LoggedIn: true, Method: "claude.ai", Email: "me@example.com"}, false},
		{"signed out, which exits with 1", loggedOut, errors.New("exit status 1"), Status{Method: "none"}, false},
		{"not JSON", "Segmentation fault", errors.New("exit status 139"), Status{}, true},
		{"nothing", "", nil, Status{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, tt.output)
			h.claude.statusExit = tt.exit
			got, err := h.Status()
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Errorf("Status = %+v, %v; want %+v, error %v", got, err, tt.want, tt.wantErr)
			}
			if want := []string{"claude", "auth", "status", "--json"}; !slices.Equal(h.claude.argvs[0], want) {
				t.Errorf("ran %q, want %q", h.claude.argvs[0], want)
			}
		})
	}
}

func TestLogout(t *testing.T) {
	h := newHarness(t, loggedOut)
	if err := h.Logout(); err != nil {
		t.Fatal(err)
	}
	if want := []string{"claude", "auth", "logout"}; !slices.Equal(h.claude.argvs[0], want) {
		t.Errorf("ran %q, want %q", h.claude.argvs[0], want)
	}
	h.Service.start = func(context.Context, string, []string) (io.WriteCloser, io.Reader, func() error, error) {
		return nopCloser{io.Discard}, strings.NewReader(""), func() error { return errors.New("exit status 1") }, nil
	}
	if err := h.Logout(); err == nil || err.Error() != "Could not sign out of Claude" {
		t.Errorf("failed Logout = %v", err)
	}
}
