package github_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/nednella/orchestrator/desktop/github"
	"github.com/nednella/orchestrator/desktop/internal/apptest"
	"github.com/nednella/orchestrator/internal/gittest"
)

func TestMain(m *testing.M) { os.Exit(apptest.Main(m)) }

// folder holds the way of the thread id to GitHub.
func folder(h *apptest.Harness, id string) string {
	return filepath.Join(h.State, "github", path.Base(id))
}

var passLine = regexp.MustCompile(`oauth_token: (\S+)`)

func passOf(t *testing.T, h *apptest.Harness, id string) string {
	t.Helper()
	hosts, err := os.ReadFile(filepath.Join(folder(h, id), "hosts.yml"))
	if err != nil {
		t.Fatal(err)
	}
	return passLine.FindStringSubmatch(string(hosts))[1]
}

// ask sends a request as the gh of a caller with pass does, and gives back what the app answers.
func ask(t *testing.T, h *apptest.Harness, pass, method, address string) string {
	t.Helper()
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(context.Context, string, string) (net.Conn, error) {
		return net.Dial("unix", filepath.Join(h.State, "gh.sock"))
	}}}
	req, err := http.NewRequest(method, "http://api.github.com"+address, strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "token "+pass)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return string(body)
}

const (
	comment = "/repos/acme/widgets/issues/7/comments"
	reached = "no GitHub in tests" // the app passed the request on
)

func TestNoThreadHoldsTheToken(t *testing.T) {
	for name, o := range map[string]apptest.Options{
		"from gh":              {},
		"from 1Password":       {LoggedOut: true, Env: []string{"HOME=" + github.HomeWithPlugin(t)}},
		"from the environment": {LoggedOut: true, Op: func() ([]byte, error) { return nil, errors.New("not asked") }, Env: []string{"GITHUB_TOKEN=" + apptest.GitHubToken}},
	} {
		t.Run(name, func(t *testing.T) {
			h := apptest.NewWith(t, o)
			v, err := h.NewThread("work", "hello", "", "", "full")
			if err != nil {
				t.Fatal(err)
			}
			apptest.Eventually(t, "the connection", func() bool { return h.GitHubStatus().State == "connected" })

			tmux := func(args ...string) string {
				out, err := exec.Command("tmux", append([]string{"-L", h.Socket}, args...)...).CombinedOutput()
				if err != nil {
					t.Fatalf("tmux %v: %v: %s", args, err, out)
				}
				return string(out)
			}
			session := tmux("show-environment", "-t", "="+v.ID)
			pane := strings.TrimSpace(tmux("display-message", "-p", "-t", "="+v.ID+":", "#{pane_pid}"))
			process, err := exec.Command("ps", "-Ewwo", "command=", "-p", pane).Output()
			if err != nil {
				t.Fatal(err)
			}
			for where, text := range map[string]string{"the tmux server's environment": tmux("show-environment", "-g"), "the session's environment": session, "the host's process": string(process)} {
				if strings.Contains(text, apptest.GitHubToken) {
					t.Errorf("%s holds the token", where)
				}
			}
			for _, want := range []string{"GH_CONFIG_DIR=" + folder(h, v.ID), "PATH=" + filepath.Join(h.State, "github", "bin") + ":"} {
				if !strings.Contains(string(process), want) {
					t.Errorf("the thread runs without %s", want)
				}
			}
			for _, root := range []string{h.State, h.Dir} {
				filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
					if err != nil || !d.Type().IsRegular() {
						return nil
					}
					if data, _ := os.ReadFile(path); bytes.Contains(data, []byte(apptest.GitHubToken)) {
						t.Errorf("%s holds the token", path)
					}
					return nil
				})
			}
		})
	}
}

func TestAThreadsPassFollowsItsAccessAndItsLife(t *testing.T) {
	h := apptest.New(t)
	v, err := h.NewThread("work", "", "", "", "read")
	if err != nil {
		t.Fatal(err)
	}
	pass := passOf(t, h, v.ID)
	if got := ask(t, h, pass, "POST", comment); !strings.Contains(got, "Read access") {
		t.Errorf("a write of a Read thread = %s", got)
	}
	if err := h.SetAccess(v.ID, "supervised"); err != nil {
		t.Fatal(err)
	}
	if got := ask(t, h, pass, "POST", comment); !strings.Contains(got, reached) {
		t.Errorf("a write once it may = %s", got)
	}

	h.App.Stop()
	second := h.Restart(t)
	apptest.Eventually(t, "a new pass for the thread that ran on", func() bool { return second.App.GitHub().Granted(v.ID) })
	if got := ask(t, second, pass, "POST", comment); !strings.Contains(got, "does not know this caller") {
		t.Errorf("the old app's pass = %s", got)
	}
	pass = passOf(t, second, v.ID)
	if got := ask(t, second, pass, "POST", comment); !strings.Contains(got, reached) {
		t.Errorf("the new pass = %s", got)
	}

	if err := second.SettleThread(v.ID); err != nil {
		t.Fatal(err)
	}
	apptest.Eventually(t, "the end of the pass", func() bool { return !apptest.Exists(folder(second, v.ID)) })
	if got := ask(t, second, pass, "GET", "/user"); !strings.Contains(got, "does not know this caller") {
		t.Errorf("the pass of a sleeping thread = %s", got)
	}
	if _, err := second.WakeThread(v.ID); err != nil {
		t.Fatal(err)
	}
	if got := ask(t, second, passOf(t, second, v.ID), "GET", "/user"); !strings.Contains(got, reached) {
		t.Errorf("the pass of a woken thread = %s", got)
	}
}

func TestAWakeAddsTheOwnersOfNewProjects(t *testing.T) {
	h := apptest.New(t)
	v, err := h.NewThread("work", "", "", "", "supervised")
	if err != nil {
		t.Fatal(err)
	}
	knows := func(owner string) bool {
		config, err := os.ReadFile(filepath.Join(folder(h, v.ID), "gitconfig"))
		if err != nil {
			t.Fatal(err)
		}
		return strings.Contains(string(config), "git@github.com:"+owner+"/")
	}
	other := t.TempDir()
	gittest.Run(t, other, "init")
	gittest.Run(t, other, "remote", "add", "origin", "git@github.com:globex/gadgets.git")
	if _, err := h.AddProjectDir(other); err != nil {
		t.Fatal(err)
	}
	if knows("globex") {
		t.Error("the running thread has a rule for globex already, so this tests no wake")
	}
	if err := h.SettleThread(v.ID); err != nil {
		t.Fatal(err)
	}
	apptest.Eventually(t, "the end of the pass", func() bool { return !apptest.Exists(folder(h, v.ID)) })
	if _, err := h.WakeThread(v.ID); err != nil {
		t.Fatal(err)
	}
	if !knows("globex") {
		t.Error("the woken thread has no rule for globex")
	}
}

func TestTheAppWithoutAToken(t *testing.T) {
	refused := func() ([]byte, error) {
		return nil, errors.New("op read: exit status 1: [ERROR] 2026/12/22 authorization prompt dismissed, please try again")
	}
	h := apptest.NewWith(t, apptest.Options{LoggedOut: true, Op: refused, Env: []string{"HOME=" + github.HomeWithPlugin(t)}})
	apptest.Eventually(t, "the refusal", func() bool { return h.GitHubStatus().State == "missing" })
	if got := h.GitHubStatus().Reason; got != "The 1Password prompt was refused." {
		t.Errorf("reason = %q", got)
	}
	const why = "GitHub is not connected: The 1Password prompt was refused."
	if _, err := h.Issues(true); err == nil || err.Error() != why {
		t.Errorf("issues = %v", err)
	}
	if got := h.PullRequests().Error; got != why {
		t.Errorf("pull requests = %q", got)
	}
	v, err := h.NewThread("work", "", "", "", "supervised")
	if err != nil {
		t.Fatalf("a thread without a token: %v", err)
	}
	if got := ask(t, h, passOf(t, h, v.ID), "GET", "/user"); !strings.Contains(got, why) {
		t.Errorf("the thread's gh = %s", got)
	}
	h.RefreshPRs()
	if n := h.Rec.Count("network"); n != 0 {
		t.Errorf("a missing token showed as %d changes of the network", n)
	}
	if got := h.Rec.Warnings(); len(got) != 0 {
		t.Errorf("warnings = %+v", got)
	}

	h.GH.SetOp(nil)
	h.ConnectGitHub()
	if got := h.GitHubStatus().State; got != "connected" {
		t.Errorf("after Retry: %s", got)
	}
	apptest.Eventually(t, "the issues", func() bool { return len(h.Rec.LastIssues()) == 6 })
	if h.Snapshot().Project.Repo != "acme/widgets" {
		t.Errorf("project = %+v", h.Snapshot().Project)
	}
}
