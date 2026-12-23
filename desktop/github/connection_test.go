package github

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nednella/orchestrator/desktop/internal/run"
)

func gives(token string) func() ([]byte, error) {
	return func() ([]byte, error) { return []byte(token + "\n"), nil }
}

func fails(err error) func() ([]byte, error) {
	return func() ([]byte, error) { return nil, err }
}

// HomeWithPlugin is a home folder where the 1Password plugin for gh is set up.
func HomeWithPlugin(t *testing.T) string {
	t.Helper()
	return homeWith(t, `{"account_id":"acc","entrypoint":["gh"],"credentials":[{"plugin":"github","vault_id":"vault","item_id":"item"}]}`)
}

func homeWith(t *testing.T, plugin string) string {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, ".config", "op", "plugins")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "gh.json"), []byte(plugin), 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}

// Only op may hold the token besides the app: a gh that op starts has it in its environment, for every process to read.
func TestTheTokenComesStraightFromOp(t *testing.T) {
	var asked [][]string
	c := newConnection(func(_ context.Context, _, name string, args ...string) ([]byte, error) {
		asked = append(asked, append([]string{name}, args...))
		if name == "gh" {
			return nil, errors.New("logged out")
		}
		return []byte(ownersToken), nil
	}, []string{"HOME=" + HomeWithPlugin(t)}, "", func(string, any) {})
	c.connect(t.Context())
	want := []string{"op", "read", "--account", "acc", "op://vault/item/token"}
	if len(asked) != 2 || !slices.Equal(asked[1], want) || c.now().State != connected {
		t.Errorf("asked %q, status %+v", asked, c.now())
	}
}

func TestNoPluginAsksNothingOfOp(t *testing.T) {
	for name, home := range map[string]string{"no file": t.TempDir(), "no item": homeWith(t, `{"account_id":"acc","credentials":[]}`), "no JSON": homeWith(t, "{")} {
		t.Run(name, func(t *testing.T) {
			c := newConnection(commands{gh: fails(errors.New("logged out")), op: func() ([]byte, error) { panic("asked op") }}.run, []string{"HOME=" + home}, "", func(string, any) {})
			c.connect(t.Context())
			if got := c.now(); got != (Status{State: missing, Reason: reasonNoPlugin}) {
				t.Errorf("status = %+v", got)
			}
		})
	}
}

func TestConnect(t *testing.T) {
	loggedOut := fails(errors.New("gh auth: exit status 1: no oauth token found for github.com"))
	never := func() ([]byte, error) { panic("asked for a token it had") }
	home := "HOME=" + HomeWithPlugin(t)
	for name, c := range map[string]struct {
		given   string
		env     []string
		gh, op  func() ([]byte, error)
		reason  string // "" for connected
		partial bool   // reason is only the start
	}{
		"given":           {given: ownersToken, gh: never, op: never},
		"gh is logged in": {gh: gives(ownersToken), op: never},
		"1Password":       {gh: loggedOut, op: gives(ownersToken)},
		"refused":         {gh: loggedOut, op: fails(errors.New("op read: exit status 1: [ERROR] 2026/12/22 authorization prompt dismissed, please try again")), reason: reasonRefused},
		"timed out in op": {gh: loggedOut, op: fails(errors.New("op read: exit status 1: [ERROR] 2026/12/22 authorization timeout")), reason: reasonTimedOut},
		"locked":          {gh: loggedOut, op: fails(errors.New("op read: exit status 1: [ERROR] 2026/12/22 17:57:26 response: promptError")), reason: reasonNoPrompt},
		"no op":           {gh: loggedOut, op: fails(&exec.Error{Name: "op", Err: exec.ErrNotFound}), reason: reasonNoOp},
		"another failure": {gh: loggedOut, op: fails(errors.New("op read: exit status 1: no plugin")), reason: "1Password gave no token: ", partial: true},
		"no token":        {gh: gives(""), op: gives("Signed in"), reason: "1Password gave no token: no token came back"},
		"off":             {env: []string{"ORCHESTRATOR_GITHUB=off"}, given: ownersToken, gh: never, op: never, reason: reasonOff},
	} {
		t.Run(name, func(t *testing.T) {
			conn := newConnection(commands{gh: c.gh, op: c.op}.run, append(c.env, home), c.given, func(string, any) {})
			conn.connect(t.Context())
			token, err := conn.tokenNow(t.Context())
			got := conn.now()
			if c.reason == "" {
				if token != ownersToken || err != nil || got != (Status{State: connected}) {
					t.Errorf("connected = %v, %v, %+v", token != "", err, got)
				}
				return
			}
			if token != "" || !errors.Is(err, ErrNotConnected) || got.State != missing {
				t.Errorf("connected = %v, %v, %+v", token != "", err, got)
			}
			if got.Reason != c.reason && !(c.partial && strings.HasPrefix(got.Reason, c.reason)) {
				t.Errorf("reason = %q, want %q", got.Reason, c.reason)
			}
		})
	}
}

func TestAPromptNobodyAnswersTimesOut(t *testing.T) {
	c := newConnection(func(ctx context.Context, _, _ string, _ ...string) ([]byte, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}, []string{"HOME=" + HomeWithPlugin(t)}, "", func(string, any) {})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	c.connect(ctx)
	if got := c.now().Reason; got != reasonTimedOut {
		t.Errorf("reason = %q", got)
	}
}

// The window waits for some calls of the app's own, so they do not wait for the owner to answer 1Password.
func TestTheAppDoesNotWaitForTheOwner(t *testing.T) {
	answer, prompted := make(chan struct{}), make(chan struct{})
	prompt := sync.OnceFunc(func() { close(prompted) })
	c := newConnection(commands{gh: fails(errors.New("logged out")), op: func() ([]byte, error) {
		prompt()
		<-answer
		return []byte(ownersToken), nil
	}}.run, []string{"HOME=" + HomeWithPlugin(t)}, "", func(string, any) {})
	var regained atomic.Int32
	c.regain = func() { regained.Add(1) }
	done := make(chan struct{})
	go func() { c.connect(t.Context()); close(done) }()
	<-prompted
	if err := c.ready(t.Context()); !errors.Is(err, ErrNotConnected) || !strings.Contains(err.Error(), reasonWaiting) {
		t.Errorf("ready = %v", err)
	}
	waited := make(chan error)
	go func() { _, err := c.tokenNow(t.Context()); waited <- err }()
	close(answer)
	if err := <-waited; err != nil {
		t.Errorf("a thread's call = %v", err)
	}
	<-done
	if regained.Load() != 1 {
		t.Errorf("read again %d times, want once", regained.Load())
	}
	c.connect(t.Context())
	if regained.Load() != 1 {
		t.Error("read again although no call failed since")
	}
}

func TestATokenGitHubRefuses(t *testing.T) {
	f := connectedStart(t)
	f.hub.answer = answering(401, `{"message":"Bad credentials"}`)
	if code, body := f.ask(t, reader, "GET", api+"/user", ""); code != 503 || !strings.Contains(body, reasonExpired) {
		t.Errorf("%d %s", code, body)
	}
	if got := f.conn.now(); got != (Status{State: missing, Reason: reasonExpired}) {
		t.Errorf("status = %+v", got)
	}
	called := false
	r := f.Runner(func(context.Context, string, string, ...string) ([]byte, error) { called = true; return nil, nil })
	if _, err := r(t.Context(), "", "gh", "api", "user"); !errors.Is(err, ErrNotConnected) || called {
		t.Errorf("a call of the app = %v, ran = %v", err, called)
	}
	f.noToken(t)
}

func TestTheAppsCallsHoldNoToken(t *testing.T) {
	f := connectedStart(t)
	r := f.Runner(func(ctx context.Context, _, name string, args ...string) ([]byte, error) {
		env := strings.Join(run.AddedEnv(ctx), "\n")
		if name == "gh" && !strings.Contains(env, "GH_CONFIG_DIR="+f.folder(theApp)) || strings.Contains(env+strings.Join(args, " "), ownersToken) {
			t.Errorf("%s got %s", name, env)
		}
		if name == "git" && args[0] == "status" && env != "" {
			t.Errorf("git status got %s", env)
		}
		return nil, nil
	})
	for _, call := range [][]string{{"gh", "api", "user"}, {"git", "fetch"}, {"git", "status"}} {
		if _, err := r(t.Context(), t.TempDir(), call[0], call[1:]...); err != nil {
			t.Error(err)
		}
	}
}

func TestTakeToken(t *testing.T) {
	token, rest := TakeToken([]string{"A=b", "GITHUB_TOKEN=two", "GH_TOKEN=one"})
	if token != "one" || strings.Join(rest, " ") != "A=b" {
		t.Errorf("TakeToken = %q, %v", token, rest)
	}
}

func TestRetryOpensAGatewayThatCouldNotOpen(t *testing.T) {
	first := connectedStart(t)
	second := New(Options{Run: commands{}.run, Token: ownersToken, StateDir: first.state, Emit: func(string, any) {}})
	if err := second.Start(t.Context()); err == nil {
		t.Fatal("two apps answer on one socket")
	}
	if got := second.Connect(t.Context()); got.State != missing || !strings.Contains(got.Reason, "another orchestrator") {
		t.Errorf("status = %+v", got)
	}
	first.Stop()
	defer second.Stop()
	if got := second.Connect(t.Context()); got.State != connected {
		t.Errorf("status once the first closed = %+v", got)
	}
}
