package browser_test

import (
	"bytes"
	"errors"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nednella/orchestrator/desktop/internal/apptest"
	ctl "github.com/nednella/orchestrator/internal/control"
)

// browserCmd runs an orchestrator browser command the way the cli sends it: flags become options.
func browserCmd(t *testing.T, h *apptest.Harness, thread string, args ...string) (string, error) {
	t.Helper()
	var pos []string
	opts := map[string]string{}
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "--caption":
			i++
			opts[a[2:]] = args[i]
		case "--full", "--front":
			opts[a[2:]] = "1"
		default:
			pos = append(pos, a)
		}
	}
	resp := h.AskTool(t, ctl.Request{Cmd: "browser", Thread: thread, Args: pos, Opts: opts, TimeoutMs: 60_000})
	if !resp.OK {
		return "", errors.New(resp.Error)
	}
	return strings.TrimSpace(resp.Out), nil
}

func mustBrowser(t *testing.T, h *apptest.Harness, thread string, args ...string) string {
	t.Helper()
	out, err := browserCmd(t, h, thread, args...)
	if err != nil {
		t.Fatalf("orchestrator browser %s: %v", strings.Join(args, " "), err)
	}
	return out
}

func profileRunning(profile string) bool {
	return exec.Command("pgrep", "-f", profile).Run() == nil
}

func TestBrowserAgentCLI(t *testing.T) {
	t.Parallel()
	h, s := browserHarness(t)
	srv := demoServer(t)
	profile := filepath.Join(h.State, "data", "main", "browser")

	out := mustBrowser(t, h, s.ID, "open", srv.URL)
	if !strings.Contains(out, "Demo") || !strings.Contains(out, srv.URL) {
		t.Errorf("open printed %q", out)
	}
	if got, _ := h.Thread(s.ID); !got.Browser {
		t.Error("the thread does not show its browser")
	}
	if out := mustBrowser(t, h, s.ID, "open", srv.URL+"/second", "--front"); !strings.Contains(out, "Second") {
		t.Errorf("open --front printed %q", out)
	}

	t.Run("screenshot becomes evidence", func(t *testing.T) {
		mustBrowser(t, h, s.ID, "open", srv.URL)
		before := h.Rec.Count("attention")
		out := mustBrowser(t, h, s.ID, "screenshot", "--caption", "the demo page")
		items := h.Evidence(s.ID)
		if len(items) != 1 {
			t.Fatalf("evidence = %+v", items)
		}
		id, path, ok := strings.Cut(strings.TrimPrefix(out, "filed as evidence "), ": ")
		if !strings.HasPrefix(out, "filed as evidence ") || !ok || id != items[0].ID {
			t.Fatalf("screenshot answered %q, want the id %q and the path", out, items[0].ID)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("the printed path %q: %v", path, err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil || img.Bounds().Dx() == 0 || img.Bounds().Dy() == 0 {
			t.Errorf("screenshot = %v, %v", img, err)
		}
		if items[0].Caption != "the demo page" || items[0].Source != "agent" || items[0].Kind != "image" ||
			!strings.HasPrefix(items[0].URL, "/media/main/evidence/") {
			t.Fatalf("evidence = %+v", items)
		}
		srvMedia := httptest.NewServer(h.App.Media())
		defer srvMedia.Close()
		if resp, err := http.Get(srvMedia.URL + items[0].URL); err != nil || resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" {
			t.Errorf("serving the screenshot: %v %v", resp, err)
		}
		if got, _ := h.Thread(s.ID); got.Evidence != 1 {
			t.Errorf("thread evidence count = %d", got.Evidence)
		}
		if h.Rec.Count("attention") != before+1 || h.Rec.Count("evidence") == 0 {
			t.Error("no attention or evidence event for the agent's screenshot")
		}

		_, full, _ := strings.Cut(mustBrowser(t, h, s.ID, "screenshot", "--full"), ": ")
		data, err = os.ReadFile(full)
		if err != nil {
			t.Fatal(err)
		}
		if img, err := png.Decode(bytes.NewReader(data)); err != nil || img.Bounds().Dy() < 3000 {
			t.Errorf("full page screenshot: %v %v", img, err)
		}
	})

	t.Run("errors", func(t *testing.T) {
		for _, args := range [][]string{
			{"open"},
			{"open", "javascript:alert(1)"},
			{"open", "http://127.0.0.1:1"},
			{"frobnicate"},
			{"click", "e1"},
			{"snapshot"},
			{"eval", "1"},
		} {
			if out, err := browserCmd(t, h, s.ID, args...); err == nil {
				t.Errorf("orchestrator browser %s succeeded: %q", strings.Join(args, " "), out)
			}
		}
		if _, err := browserCmd(t, h, s.ID, "click", "e1"); err == nil || !strings.Contains(err.Error(), "unknown browser action") {
			t.Errorf("a removed action's error = %v", err)
		}
		if out, err := browserCmd(t, h, "", "open", srv.URL); err == nil || !strings.Contains(err.Error(), "no calling thread") {
			t.Errorf("without a thread: %q, %v", out, err)
		}
	})

	t.Run("closing the tab ends the browser", func(t *testing.T) {
		h.BrowserClose(s.ID)
		if got, _ := h.Thread(s.ID); got.Browser {
			t.Error("the thread still shows a browser")
		}
		if st := h.BrowserState(s.ID); st.Open {
			t.Errorf("state = %+v", st)
		}
		eventually(t, "the browser to stop", func() bool { return !profileRunning(profile) })
	})
}

func TestBrowserNeedsAKnownAction(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	for _, args := range [][]string{nil, {"help"}, {"tab", "x"}} {
		if resp := h.AskTool(t, ctl.Request{Cmd: "browser", Args: args}); resp.OK || !strings.Contains(resp.Error, "open, screenshot or close") {
			t.Errorf("browser %v = %+v, want a refusal naming the actions", args, resp)
		}
	}
}

func TestBrowserTabs(t *testing.T) {
	t.Parallel()
	h, s := browserHarness(t)
	srv := demoServer(t)
	b := h.App.Browsers()
	b.SetDialogWait(100 * time.Millisecond)
	eval := func(js string) string {
		t.Helper()
		out, err := b.Eval(t.Context(), s.ID, js)
		if err != nil {
			t.Fatalf("%s: %v", js, err)
		}
		return out
	}
	pages := func() int { return h.BrowserState(s.ID).Pages }

	mustBrowser(t, h, s.ID, "open", srv.URL)
	eventually(t, "the opened page, titled Demo", func() bool {
		st := h.BrowserState(s.ID)
		return st.Pages == 1 && st.Title == "Demo"
	})

	t.Run("a tab the page opens is the thread's", func(t *testing.T) {
		if err := b.OpenTab(t.Context(), s.ID, srv.URL+"/second"); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the second page", func() bool { return pages() == 2 })
		eventually(t, "the state to follow it", func() bool {
			st := h.BrowserState(s.ID)
			return st.Title == "Second" && st.URL == srv.URL+"/second"
		})
	})

	t.Run("console from the new page reaches the thread", func(t *testing.T) {
		eval(`console.error("from the tab")`)
		eventually(t, "the console line", func() bool { return slices.Contains(h.BrowserState(s.ID).Console, "console.error: from the tab") })
	})

	t.Run("a dialog on the new page is dismissed", func(t *testing.T) {
		eval(`setTimeout(() => { window.answer = confirm("Delete?") }, 0)`)
		line := `dialog dismissed after 100ms: confirm "Delete?"`
		eventually(t, "the dialog line", func() bool { return slices.Contains(h.BrowserState(s.ID).Console, line) })
		eventually(t, "the page to go on", func() bool { return eval("window.answer") == "false" })
	})

	t.Run("a page that closes leaves the thread open", func(t *testing.T) {
		_, _ = b.Eval(t.Context(), s.ID, "window.close()")
		eventually(t, "1 page", func() bool { return pages() == 1 })
		if st := h.BrowserState(s.ID); !st.Open || st.Title != "Demo" {
			t.Errorf("state = %+v", st)
		}
	})

	t.Run("close closes the window with every tab", func(t *testing.T) {
		if err := b.OpenTab(t.Context(), s.ID, srv.URL+"/second"); err != nil {
			t.Fatal(err)
		}
		eventually(t, "two pages", func() bool { return pages() == 2 })
		if out := mustBrowser(t, h, s.ID, "close"); out != "closed your window" {
			t.Errorf("close printed %q", out)
		}
		if st := h.BrowserState(s.ID); st.Open || b.Has(s.ID) {
			t.Errorf("state after close = %+v", st)
		}
	})
}
