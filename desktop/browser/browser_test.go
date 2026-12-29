package browser

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestStrayBrowserIsReplaced(t *testing.T) {
	t.Parallel()
	dir, err := os.MkdirTemp("", "orcb")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	first := New(dir, func(string, any) {}, testEnv())
	if !first.Available() {
		t.Skip("no Chrome for Testing installed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	defer first.CloseAll()
	if _, err := first.Open(ctx, "p/1", "about:blank"); err != nil {
		t.Fatal(err)
	}
	old := first.tab("p/1").proc
	// The app was killed: a new one starts on the same profile while the old browser still runs, but does not answer
	// on the port the new one knows.
	other, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	if err := first.savePort("p", other); err != nil {
		t.Fatal(err)
	}
	second := New(dir, func(string, any) {}, testEnv())
	defer second.CloseAll()
	if _, err := second.Open(ctx, "p/1", "about:blank"); err != nil {
		t.Fatalf("the restarted app could not get a browser: %v", err)
	}
	select {
	case <-old.gone:
	case <-time.After(10 * time.Second):
		t.Fatal("the browser that does not answer on its port still runs")
	}
}

func TestStartReclaimsARunningBrowserAndItsWindows(t *testing.T) {
	t.Parallel()
	dir, err := os.MkdirTemp("", "orcb")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	label := func(id string) string { return "demo · " + id }
	first := New(dir, func(string, any) {}, testEnv())
	if !first.Available() {
		t.Skip("no Chrome for Testing installed")
	}
	first.Hook(label, func() {})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<title>Tab</title>")) }))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	defer first.CloseAll()
	if _, err := first.Open(ctx, "p/1", srv.URL); err != nil {
		t.Fatal(err)
	}
	if err := first.OpenTab(ctx, "p/1", srv.URL+"/two"); err != nil {
		t.Fatal(err)
	}
	waitPages(t, first, "p/1", 2)
	if _, err := first.Open(ctx, "p/2", "about:blank"); err != nil {
		t.Fatal(err)
	}
	old := first.tab("p/1").proc
	// The app forgot the browser while it ran on: the next start takes it back with the windows in it.
	first.exited(old)
	waitLabelled(t, ctx, first, old, "p/1", 2)
	second := New(dir, func(string, any) {}, testEnv())
	second.Hook(label, func() {})
	defer second.CloseAll()
	st, err := second.Open(ctx, "p/1", "")
	if err != nil {
		t.Fatalf("Open in the app that reclaims: %v", err)
	}
	if got := second.tab("p/1").proc.pid; got != old.pid {
		t.Errorf("the thread got the browser with pid %d, want the running %d", got, old.pid)
	}
	if st.Pages != 2 {
		t.Errorf("the thread got %d pages back, want its 2", st.Pages)
	}
	if n := second.State("p/2").Pages; n != 0 {
		t.Errorf("the other thread's window was taken before it opened: %d pages", n)
	}
	if _, err := second.Open(ctx, "p/2", ""); err != nil || second.State("p/2").Pages != 1 {
		t.Errorf("the other thread did not get its window back: %+v, %v", second.State("p/2"), err)
	}
	select {
	case <-old.gone:
		t.Fatal("the running browser was ended")
	default:
	}
}

func TestStopStraysEndsTheLastRunsBrowsers(t *testing.T) {
	t.Parallel()
	dir, err := os.MkdirTemp("", "orcb")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	first := New(dir, func(string, any) {}, testEnv())
	if !first.Available() {
		t.Skip("no Chrome for Testing installed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	defer first.CloseAll()
	if _, err := first.Open(ctx, "p/1", "about:blank"); err != nil {
		t.Fatal(err)
	}
	gone := first.tab("p/1").proc.gone
	// The app was killed: a new one starts while the old browser still runs.
	New(dir, func(string, any) {}, testEnv()).StopStrays()
	select {
	case <-gone:
	case <-time.After(10 * time.Second):
		t.Fatal("the last run's browser still runs")
	}
}

func TestStartForgetsTheLastRunsPages(t *testing.T) {
	t.Parallel()
	b, ctx := newTestBrowsers(t)
	saved := filepath.Join(b.dataDir, "p", "browser", "Default", "Sessions", "Session_1")
	if err := os.MkdirAll(filepath.Dir(saved), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(saved, []byte("old pages"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Open(ctx, "p/1", "about:blank"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(saved); !os.IsNotExist(err) {
		t.Errorf("the last run's session file is still there: %v", err)
	}
}

func TestDroppedConnectionIsRemade(t *testing.T) {
	t.Parallel()
	b, ctx := newTestBrowsers(t)
	if _, err := b.Open(ctx, "p/1", "data:text/html,<title>Kept</title>"); err != nil {
		t.Fatal(err)
	}
	p := b.tab("p/1").proc
	// Open returns once the navigation is accepted, so the page may still be loading and have no title yet.
	for loaded := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if got, err := b.Eval(ctx, "p/1", "document.readyState + ' ' + document.title"); err == nil && got == `"complete [] Kept"` {
			break
		}
		if time.Now().After(loaded) {
			t.Fatal("the page did not finish loading")
		}
	}
	dropped := p.conn()
	dropped.close()
	deadline := time.Now().Add(10 * time.Second)
	for p.conn() == dropped {
		if time.Now().After(deadline) {
			t.Fatal("the connection was not remade")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !b.Has("p/1") {
		t.Fatal("the thread lost its browser when the connection dropped")
	}
	if got, err := b.Eval(ctx, "p/1", "document.title"); err != nil || got != `"[] Kept"` {
		t.Errorf("Eval over the remade connection = %s, %v", got, err)
	}
	if _, err := b.Open(ctx, "p/2", "about:blank"); err != nil {
		t.Fatalf("Open after the drop: %v", err)
	}
	select {
	case <-p.gone:
		t.Fatal("the browser was ended")
	default:
	}
}

func TestOpenLeavesAnotherThreadsPagesAlone(t *testing.T) {
	t.Parallel()
	b, ctx := newTestBrowsers(t)
	// Every thread gets the same label, as a page's would read when its thread cannot be named.
	if _, err := b.Open(ctx, "p/1", "about:blank"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Open(ctx, "p/2", "about:blank"); err != nil {
		t.Fatal(err)
	}
	first, _ := b.tab("p/1").activePage()
	second, _ := b.tab("p/2").activePage()
	if first.targetID == second.targetID {
		t.Fatal("the second thread took the first thread's page")
	}
	b.Close(ctx, "p/1")
	time.Sleep(500 * time.Millisecond)
	if st := b.State("p/2"); !st.Open || st.Pages != 1 {
		t.Errorf("closing one thread's browser left the other's as %+v", st)
	}
}

func TestPIDsAreTheRunningBrowsers(t *testing.T) {
	t.Parallel()
	b, ctx := newTestBrowsers(t)
	if pids := b.PIDs(); len(pids) != 0 {
		t.Fatalf("PIDs before a browser = %v", pids)
	}
	if _, err := b.Open(ctx, "p/1", "about:blank"); err != nil {
		t.Fatal(err)
	}
	if pids := b.PIDs(); len(pids) != 1 || pids[0] != b.tab("p/1").proc.pid {
		t.Errorf("PIDs = %v", pids)
	}
}

func TestNoBrowserFound(t *testing.T) {
	t.Parallel()
	b := New(t.TempDir(), func(string, any) {}, testEnv())
	b.binary = ""
	if b.Available() {
		t.Error("available without a browser")
	}
	st, err := b.Open(context.Background(), "p/1", "")
	if err == nil || !strings.Contains(st.Error, "no Chrome for Testing") {
		t.Errorf("Open = %+v, %v", st, err)
	}
	if s := b.State("p/1"); s.Open || s.ID != "p/1" {
		t.Errorf("state = %+v", s)
	}
}

// testEnv is the process's environment with the browser headless: a test never opens a window on the owner's screen.
func testEnv() []string { return append(os.Environ(), "ORCHESTRATOR_BROWSER_HEADLESS=1") }

func TestFindBrowserSkipsTheOwnersBrowser(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	env := []string{"HOME=" + home, "ORCHESTRATOR_BROWSER="}
	install := func(app string) string {
		p := filepath.Join(home, "Applications", app)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	brave := install("Brave Browser.app/Contents/MacOS/Brave Browser")
	if got := findBrowser(env); got == brave {
		t.Errorf("findBrowser picked the owner's Brave: %s", got)
	}
	cft := install(chromeForTesting)
	if got := findBrowser(env); got != cft {
		t.Errorf("findBrowser = %q, want %q", got, cft)
	}
	if got := findBrowser(append(env, "ORCHESTRATOR_BROWSER="+brave)); got != brave {
		t.Errorf("findBrowser = %q, want the ORCHESTRATOR_BROWSER %q", got, brave)
	}
}

func TestLaunchArgsPerMode(t *testing.T) {
	t.Parallel()
	b := New(t.TempDir(), func(string, any) {}, testEnv())
	b.headless = true
	if args := b.launchArgs("/p", 24680); !slices.Contains(args, "--headless=new") || !slices.Contains(args, "--hide-scrollbars") || !slices.Contains(args, "--disable-brave-update") ||
		!slices.Contains(args, "--disable-features=MacAppCodeSignClone") {
		t.Errorf("headless args = %v", args)
	}
	b.headless = false
	args := b.launchArgs("/p", 24680)
	for _, want := range []string{"--remote-debugging-port=24680", "--user-data-dir=/p", "--disable-brave-update", "--disable-features=MacAppCodeSignClone", "--use-mock-keychain", "--disable-backgrounding-occluded-windows", "--disable-renderer-backgrounding", "--no-startup-window"} {
		if !slices.Contains(args, want) {
			t.Errorf("args lack %s: %v", want, args)
		}
	}
	if slices.Contains(args, "--headless=new") || slices.Contains(args, "--hide-scrollbars") {
		t.Errorf("args = %v", args)
	}
}

func TestWebAddress(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in, want string
		ok       bool
	}{
		{"example.com", "https://example.com", true},
		{"example.com/a?b=1", "https://example.com/a?b=1", true},
		{"https://example.com", "https://example.com", true},
		{"localhost:3000", "http://localhost:3000", true},
		{"127.0.0.1:8080/x", "http://127.0.0.1:8080/x", true},
		{"about:blank", "about:blank", true},
		{"  spaced.dev  ", "https://spaced.dev", true},
		{"javascript:alert(1)", "", false},
		{"", "", false},
	}
	for _, tt := range tests {
		got, err := webAddress(tt.in)
		if (err == nil) != tt.ok || got != tt.want {
			t.Errorf("webAddress(%q) = %q, %v", tt.in, got, err)
		}
	}
}

func newTestBrowsers(t *testing.T) (*Browsers, context.Context) {
	t.Helper()
	b := New(t.TempDir(), func(string, any) {}, testEnv())
	if !b.Available() {
		t.Skip("no Chrome for Testing installed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	t.Cleanup(func() { cancel(); b.CloseAll() })
	return b, ctx
}

func TestConcurrentOpensShareOneTab(t *testing.T) {
	t.Parallel()
	b, ctx := newTestBrowsers(t)
	var wg sync.WaitGroup
	states := make([]BrowserState, 2)
	for i := range states {
		wg.Go(func() {
			st, err := b.Open(ctx, "p/1", "about:blank")
			if err != nil {
				t.Errorf("Open %d: %v", i, err)
			}
			states[i] = st
		})
	}
	wg.Wait()
	if !states[0].Open || !states[1].Open || states[0].ID != states[1].ID {
		t.Errorf("the two opens returned %+v and %+v", states[0], states[1])
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.tabs) != 1 || b.procs["p"] == nil || b.procs["p"].tabs != 1 {
		t.Errorf("%d tabs, browser counts %d", len(b.tabs), b.procs["p"].tabs)
	}
}

func TestOpenReportsAFirstPageThatFails(t *testing.T) {
	t.Parallel()
	b, ctx := newTestBrowsers(t)
	st, err := b.Open(ctx, "p/1", "http://127.0.0.1:1/")
	if err == nil || !strings.Contains(err.Error(), "could not open") {
		t.Errorf("Open of an address nobody serves = %v", err)
	}
	if !st.Open || !b.Has("p/1") {
		t.Errorf("the tab did not stay open: %+v", st)
	}
}

func TestBrowserStopsWhenItsFirstWindowCannotOpen(t *testing.T) {
	t.Parallel()
	b, ctx := newTestBrowsers(t)
	p, err := b.start(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := b.Open(cancelled, "p/1", ""); err == nil {
		t.Fatal("Open with a cancelled context made a window")
	}
	select {
	case <-p.gone:
	case <-time.After(stopLimit + 2*time.Second):
		t.Error("the browser still runs with no window in it")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.procs["p"] != nil {
		t.Error("the stopped browser is still the project's")
	}
}

func TestPageTitleDropsTheLabel(t *testing.T) {
	t.Parallel()
	tests := []struct{ prefix, title, want string }{
		{"[demo · 2 fix]", "[demo · 2 fix] Example", "Example"},
		{"[demo · 2 fix]", "[demo · 2 fix]", ""},
		{"[demo · 2 fix]", "https://example.com/", "https://example.com/"},
		{"[demo · 2 fix]", "[other] Example", "[other] Example"},
		{"", "Example", "Example"},
	}
	for _, tt := range tests {
		if got := (&tab{prefix: tt.prefix}).pageTitle(tt.title); got != tt.want {
			t.Errorf("pageTitle(%q) with prefix %q = %q, want %q", tt.title, tt.prefix, got, tt.want)
		}
	}
}

func TestTitleScriptQuotesTheLabel(t *testing.T) {
	t.Parallel()
	if script := titleScript(`[a "b" \ c]`); !strings.Contains(script, `"[a \"b\" \\ c]"`) {
		t.Errorf("label not quoted in %s", script)
	}
}

func TestWindowLabel(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"demo · 1 Fix", "[demo · 1 Fix]"},
		{"demo · 1 Two  spaces", "[demo · 1 Two spaces]"},
		{"demo · 1 new\nline\t!", "[demo · 1 new line !]"},
		{"  padded  ", "[padded]"},
		{"", "[]"},
	}
	for _, tt := range tests {
		if got := windowLabel(tt.in); got != tt.want {
			t.Errorf("windowLabel(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestConsoleShownKeepsTheLastLines(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	events := 0
	b := New(t.TempDir(), func(event string, _ any) {
		mu.Lock()
		defer mu.Unlock()
		if event == "browser:state" {
			events++
		}
	}, testEnv())
	tb := &tab{b: b, id: "demo/1"}
	if got := tb.snapshotState().Console; got == nil || len(got) != 0 {
		t.Fatalf("Console = %#v, want an empty list", got)
	}
	for i := range 25 {
		tb.logConsole(strconv.Itoa(i))
	}
	got := tb.snapshotState().Console
	if len(got) != consoleShown || got[0] != "5" || got[consoleShown-1] != "24" {
		t.Fatalf("Console = %v, want lines 5 to 24", got)
	}
	time.Sleep(consolePublishGap * 3)
	mu.Lock()
	defer mu.Unlock()
	if events != 1 {
		t.Errorf("published %d state events for 25 lines, want 1", events)
	}
}

func TestPortIsChosenOnceAndKept(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	first := New(dir, func(string, any) {}, testEnv()).Port("demo")
	if first < portMin || first > portMax {
		t.Fatalf("port = %d, want %d to %d", first, portMin, portMax)
	}
	if again := New(dir, func(string, any) {}, testEnv()).Port("demo"); again != first {
		t.Errorf("a new app got port %d, want the saved %d", again, first)
	}
	if other := New(dir, func(string, any) {}, testEnv()).Port("other"); other == 0 {
		t.Error("a second project got no port")
	}
	if _, err := os.Stat(filepath.Join(dir, "demo", "browser-port")); err != nil {
		t.Errorf("the port is not saved beside the profile: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "demo", "browser")); err == nil {
		t.Error("asking for the port made the browser profile")
	}
}

func TestLaunchPortReplacesAPortSomethingElseHolds(t *testing.T) {
	t.Parallel()
	b := New(t.TempDir(), func(string, any) {}, testEnv())
	saved := b.Port("demo")
	if got, err := b.launchPort("demo"); err != nil || got != saved {
		t.Fatalf("launchPort with the saved port free = %d, %v; want %d", got, err, saved)
	}
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(saved)))
	if err != nil {
		t.Skipf("port %d taken before the test could take it: %v", saved, err)
	}
	defer l.Close()
	got, err := b.launchPort("demo")
	if err != nil || got == saved {
		t.Fatalf("launchPort with the saved port taken = %d, %v", got, err)
	}
	if b.Port("demo") != got {
		t.Error("the new port was not saved")
	}
}

func TestLaunchPortKeepsTheSavedPortWhileProcessesStart(t *testing.T) {
	t.Parallel()
	b := New(t.TempDir(), func(string, any) {}, testEnv())
	saved := b.Port("demo")
	var starts sync.WaitGroup
	for range 4 {
		starts.Go(func() {
			for range 50 {
				if err := exec.Command("true").Run(); err != nil {
					t.Error(err)
				}
			}
		})
	}
	done := make(chan struct{})
	go func() {
		starts.Wait()
		close(done)
	}()
	defer func() { <-done }()
	for looks := 1; ; looks++ {
		if got, err := b.launchPort("demo"); err != nil || got != saved {
			t.Fatalf("launchPort %d with the saved port free = %d, %v; want %d", looks, got, err, saved)
		}
		select {
		case <-done:
			return
		default:
		}
	}
}

func TestBrowserListensOnItsSavedPort(t *testing.T) {
	t.Parallel()
	b, ctx := newTestBrowsers(t)
	if _, err := b.Open(ctx, "p/1", "about:blank"); err != nil {
		t.Fatal(err)
	}
	// A port that is saved is not held, so another browser may take it before this one starts: the start then saves
	// another, which is the one the browser listens on.
	port := b.Port("p")
	resp, err := http.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/json/version")
	if err != nil {
		t.Fatalf("nothing listens on the saved port %d: %v", port, err)
	}
	resp.Body.Close()
}

func TestBrowserListensOnTheNewPortWhenTheSavedOneIsTaken(t *testing.T) {
	t.Parallel()
	b, ctx := newTestBrowsers(t)
	saved := b.Port("p")
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(saved)))
	if err != nil {
		t.Skipf("port %d taken before the test could take it: %v", saved, err)
	}
	defer l.Close()
	if _, err := b.Open(ctx, "p/1", "about:blank"); err != nil {
		t.Fatal(err)
	}
	port := b.Port("p")
	if port == saved {
		t.Fatalf("the browser took the port %d that something else holds", saved)
	}
	resp, err := http.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/json/version")
	if err != nil {
		t.Fatalf("nothing listens on the port %d the start saved: %v", port, err)
	}
	resp.Body.Close()
}

func TestAgentOpenPrintsThePageWithoutTheLabel(t *testing.T) {
	t.Parallel()
	b, ctx := newTestBrowsers(t)
	b.Hook(func(string) string { return "demo · 2 fix login" }, func() {})
	if _, err := b.Open(ctx, "p/1", "about:blank"); err != nil {
		t.Fatal(err)
	}
	out, err := b.AgentOpen(ctx, "p/1", "data:text/html,<title>Hi</title>", false)
	if want := "opened Hi - data:text/html,<title>Hi</title>"; err != nil || out != want {
		t.Errorf("AgentOpen = %q, %v; want %q", out, err, want)
	}
}

func dialogLines(b *Browsers, id string) string {
	return strings.Join(b.State(id).Console, "\n")
}

func TestDialogLeftOpenIsDismissed(t *testing.T) {
	t.Parallel()
	const page = `<!doctype html><title>Dialogs</title>`
	tests := []struct{ name, js, result, line string }{
		{"confirm", `confirm("Delete?")`, "[false,true]", `dialog dismissed after 100ms: confirm "Delete?"`},
		{"prompt", `prompt("Name?", "x")`, "[null,true]", `dialog dismissed after 100ms: prompt "Name?"`},
		{"alert", `alert("Saved")`, "[null,true]", `dialog dismissed after 100ms: alert "Saved"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, ctx := newTestBrowsers(t)
			b.SetDialogWait(100 * time.Millisecond)
			if _, err := b.Open(ctx, "p/1", "data:text/html,"+page); err != nil {
				t.Fatal(err)
			}
			// The dialog opens from a timer, so the call that starts it is not blocked by it.
			if _, err := b.Eval(ctx, "p/1", `setTimeout(() => { window.answer = `+tt.js+`; window.after = true }, 0)`); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(10 * time.Second)
			for !strings.Contains(dialogLines(b, "p/1"), tt.line) {
				if time.Now().After(deadline) {
					t.Fatalf("no line %q in the console: %q", tt.line, dialogLines(b, "p/1"))
				}
				time.Sleep(20 * time.Millisecond)
			}
			if got, err := b.Eval(ctx, "p/1", `JSON.stringify([window.answer, window.after])`); err != nil || got != strconv.Quote(tt.result) {
				t.Errorf("page state after the dismissal = %s, %v; want %s", got, err, tt.result)
			}
		})
	}
}

func TestDialogAnsweredInTimeIsLeftAlone(t *testing.T) {
	t.Parallel()
	b, ctx := newTestBrowsers(t)
	b.SetDialogWait(500 * time.Millisecond)
	if _, err := b.Open(ctx, "p/1", "about:blank"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Eval(ctx, "p/1", `setTimeout(() => { window.answer = confirm("Keep?") }, 0)`); err != nil {
		t.Fatal(err)
	}
	tb := b.tab("p/1")
	pg, _ := tb.activePage()
	for range 100 {
		tb.mu.Lock()
		open := pg.dialog != nil
		tb.mu.Unlock()
		if open {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := pg.call(ctx, "Page.handleJavaScriptDialog", map[string]any{"accept": true}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(900 * time.Millisecond)
	if got, err := b.Eval(ctx, "p/1", `window.answer`); err != nil || got != "true" {
		t.Errorf("answer = %s, %v; want true", got, err)
	}
	if lines := dialogLines(b, "p/1"); strings.Contains(lines, "dismissed") {
		t.Errorf("a dialog answered in time was reported dismissed: %q", lines)
	}
}

func TestTitleScriptLabelsTheCurrentDocument(t *testing.T) {
	t.Parallel()
	b, ctx := newTestBrowsers(t)
	b.Hook(func(string) string { return "demo · 2 fix" }, func() {})
	if _, err := b.Open(ctx, "p/1", "data:text/html,<title>Hi</title>"); err != nil {
		t.Fatal(err)
	}
	pg, _ := b.tab("p/1").activePage()
	for _, step := range []struct{ js, want string }{
		{titleScript("[demo · 2 fix]"), "[demo · 2 fix] Hi"},
		{`document.title = "Next"`, "[demo · 2 fix] Next"},
		{`document.title = ""`, "[demo · 2 fix]"},
	} {
		if _, err := pg.eval(ctx, step.js); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			raw, _ := pg.eval(ctx, "document.title")
			var title string
			_ = json.Unmarshal(raw, &title)
			if title == step.want {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("after %.20q the title is %q, want %q", step.js, title, step.want)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}

func closeTarget(t *testing.T, ctx context.Context, b *Browsers, pg *page) {
	t.Helper()
	if _, err := pg.t.proc.conn().call(ctx, "", "Target.closeTarget", map[string]any{"targetId": pg.targetID}); err != nil {
		t.Fatal(err)
	}
}

func waitPages(t *testing.T, b *Browsers, id string, want int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for b.State(id).Pages != want {
		if time.Now().After(deadline) {
			t.Fatalf("%d pages, want %d", b.State(id).Pages, want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// waitLabelled waits until the browser lists want pages with the thread's label in their title. A thread counts a
// page as soon as it claims it, before the page has the label.
func waitLabelled(t *testing.T, ctx context.Context, b *Browsers, p *browserProc, id string, want int) {
	t.Helper()
	prefix := windowLabel(b.labelFor(id))
	deadline := time.Now().Add(10 * time.Second)
	for len(b.labelledTargets(ctx, p, prefix)) != want {
		if time.Now().After(deadline) {
			t.Fatalf("%d pages with the label %s, want %d", len(b.labelledTargets(ctx, p, prefix)), prefix, want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestThreadClosesWithItsLastPage(t *testing.T) {
	t.Parallel()
	b, ctx := newTestBrowsers(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<title>Tab</title>")) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	closed := make(chan struct{}, 4)
	b.Hook(func(string) string { return "" }, func() { closed <- struct{}{} })

	if _, err := b.Open(ctx, "p/1", srv.URL); err != nil {
		t.Fatal(err)
	}
	<-closed // the open
	if err := b.OpenTab(ctx, "p/1", srv.URL+"/two"); err != nil {
		t.Fatal(err)
	}
	waitPages(t, b, "p/1", 2)

	// A page nobody opened for the thread (no opener, and its own window) is not the thread's.
	other := b.procs["p"]
	if _, err := other.conn().call(ctx, "", "Target.createTarget", map[string]any{"url": "about:blank", "newWindow": true}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	if n := b.State("p/1").Pages; n != 2 {
		t.Fatalf("a stranger's page joined the thread: %d pages", n)
	}

	pages := b.tab("p/1").pagesCopy()
	closeTarget(t, ctx, b, pages[1])
	waitPages(t, b, "p/1", 1)
	if st := b.State("p/1"); !st.Open || !b.Has("p/1") {
		t.Fatalf("closing one of two pages closed the thread: %+v", st)
	}
	select {
	case <-closed:
		t.Fatal("the thread counted as closed with a page left")
	default:
	}

	closeTarget(t, ctx, b, pages[0])
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("closing the last page did not close the thread")
	}
	if st := b.State("p/1"); st.Open || b.Has("p/1") {
		t.Errorf("state after the last page = %+v", st)
	}
	select {
	case <-other.gone:
	case <-time.After(10 * time.Second):
		t.Fatal("the browser still runs with no thread's window in it")
	}
}
