package github

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nednella/orchestrator/desktop/internal/run"
	"github.com/nednella/orchestrator/internal/environ"
	"github.com/nednella/orchestrator/internal/thread"
)

const ownersToken = "ghp_0123456789abcdefghijOWNERS"

const (
	reader = "acme-1234/reader22"
	writer = "acme-1234/writer22"
)

// fakeGitHub stands in for GitHub: it keeps each request and answers it.
type fakeGitHub struct {
	mu     sync.Mutex
	asked  []*http.Request
	bodies []string
	answer func(*http.Request) *http.Response
}

func (f *fakeGitHub) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		body, _ = io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
	}
	f.mu.Lock()
	f.asked, f.bodies = append(f.asked, r), append(f.bodies, string(body))
	answer := f.answer
	f.mu.Unlock()
	return answer(r), nil
}

func (f *fakeGitHub) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.asked)
}

func (f *fakeGitHub) last() (*http.Request, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.asked[len(f.asked)-1], f.bodies[len(f.bodies)-1]
}

func answering(code int, body string, header ...string) func(*http.Request) *http.Response {
	return func(r *http.Request) *http.Response {
		h := http.Header{}
		for i := 0; i < len(header); i += 2 {
			h.Set(header[i], header[i+1])
		}
		return &http.Response{StatusCode: code, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: r}
	}
}

// commands runs the app's own calls: gh auth token and op answer as set, anything else for real.
type commands struct {
	gh, op func() ([]byte, error)
}

func (c commands) run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	switch {
	case name == "op":
		return c.op()
	case name == "gh" && args[0] == "auth":
		return c.gh()
	}
	return run.Exec(ctx, dir, name, args...)
}

type fixture struct {
	*Gateway
	hub    *fakeGitHub
	state  string
	client *http.Client
	// others are the folders of the other projects.
	others []string
	logs   *bytes.Buffer
}

func start(t *testing.T, c commands, token string) *fixture {
	t.Helper()
	state, err := os.MkdirTemp("", "ghw") // short: a unix socket's path is
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{hub: &fakeGitHub{answer: answering(200, `{"ok":true}`)}, state: state, logs: &bytes.Buffer{}}
	log.SetOutput(f.logs)
	f.Gateway = New(Options{Run: c.run, Env: environ.Without(os.Environ(), TokenVars...), Token: token, StateDir: state, Emit: func(string, any) {}, Projects: func() []string { return f.others }})
	f.SetUpstream(f.hub)
	f.Hook(func(id string) thread.Access {
		if id == writer {
			return thread.Supervised
		}
		return thread.Read
	}, func() {})
	if err := f.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{reader, writer} {
		if err := f.Grant(t.Context(), id, state); err != nil {
			t.Fatal(err)
		}
	}
	f.client = &http.Client{
		Transport:     &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) { return net.Dial("unix", f.socket) }},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	t.Cleanup(func() {
		f.Stop()
		log.SetOutput(os.Stderr)
		os.RemoveAll(state)
	})
	return f
}

func connectedStart(t *testing.T) *fixture { return start(t, commands{}, ownersToken) }

var passLine = regexp.MustCompile(`oauth_token: (\S+)`)

func (f *fixture) pass(t *testing.T, id string) string {
	t.Helper()
	hosts, err := os.ReadFile(filepath.Join(f.folder(id), "hosts.yml"))
	if err != nil {
		t.Fatal(err)
	}
	return passLine.FindStringSubmatch(string(hosts))[1]
}

// ask sends a request as gh does, plain HTTP over the socket, as the thread id.
func (f *fixture) ask(t *testing.T, id, method, url, body string, header ...string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, strings.Replace(url, "https:", "http:", 1), strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "token "+f.pass(t, id))
	for i := 0; i < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := f.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(out)
}

const api = "https://api.github.com"

func TestAPIAddsTheTokenAndHidesIt(t *testing.T) {
	f := connectedStart(t)
	code, body := f.ask(t, reader, "GET", api+"/user?per_page=5", "", "Accept", "application/json", "X-Other", "a")
	if code != 200 || body != `{"ok":true}` {
		t.Fatalf("answer = %d %s", code, body)
	}
	req, _ := f.hub.last()
	if got := req.Header.Get("Authorization"); got != "token "+ownersToken {
		t.Error("the request to GitHub does not carry the app's token")
	}
	if req.URL.String() != api+"/user?per_page=5" || req.Header.Get("Accept") != "application/json" || req.Header.Get("X-Other") != "" {
		t.Errorf("GitHub was asked %s with %v", req.URL, req.Header["X-Other"])
	}
	f.noToken(t)
}

// noToken fails the test when a file the gateway wrote, or the log, holds the owner's token.
func (f *fixture) noToken(t *testing.T) {
	t.Helper()
	files := 0
	filepath.WalkDir(f.state, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		files++
		data, _ := os.ReadFile(path)
		if bytes.Contains(data, []byte(ownersToken)) {
			t.Errorf("%s holds the token", path)
		}
		if info, _ := d.Info(); info.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s has mode %v", path, info.Mode())
		}
		return nil
	})
	if files < 12 {
		t.Errorf("looked at %d files, want the four of each of three callers", files)
	}
	if strings.Contains(f.logs.String(), ownersToken) {
		t.Error("the log holds the token")
	}
}

func TestAPIRefuses(t *testing.T) {
	f := connectedStart(t)
	graphql := func(doc string) string { return `{"query":"` + doc + `"}` }
	merge := graphql(`mutation { mergePullRequest(input: {}) { clientMutationId } }`)
	for name, c := range map[string]struct {
		id, method, url, body string
		header                []string
	}{
		"merge by REST":                 {id: writer, method: "PUT", url: api + "/repos/a/b/pulls/5/merge"},
		"merge by GraphQL":              {id: writer, method: "POST", url: api + "/graphql", body: merge},
		"merge by a GET":                {id: writer, method: "GET", url: api + "/graphql?query=mutation"},
		"merge in the query string":     {id: writer, method: "POST", url: api + "/graphql?query=mutation", body: graphql("{ viewer { login } }")},
		"merge under a second key":      {id: writer, method: "POST", url: api + "/graphql", body: `{"query":"{ viewer { login } }","query":"mutation { mergePullRequest(input: {}) { clientMutationId } }"}`},
		"a batch":                       {id: writer, method: "POST", url: api + "/graphql", body: `[` + merge + `]`},
		"no JSON":                       {id: writer, method: "POST", url: api + "/graphql", body: `query=mutation`},
		"ready by GraphQL":              {id: writer, method: "POST", url: api + "/graphql", body: graphql(`mutation { markPullRequestReadyForReview(input: {}) { clientMutationId } }`)},
		"reviewers by GraphQL":          {id: writer, method: "POST", url: api + "/graphql", body: graphql(`mutation { requestReviews(input: {}) { clientMutationId } }`)},
		"reviewers by REST":             {id: writer, method: "POST", url: api + "/repos/a/b/pulls/5/requested_reviewers", body: `{}`},
		"a write in Read":               {id: reader, method: "POST", url: api + "/repos/a/b/issues/5/comments", body: `{}`},
		"a pull request in Read":        {id: reader, method: "POST", url: api + "/graphql", body: graphql(`mutation { createPullRequest(input: {}) { clientMutationId } }`)},
		"the app itself":                {id: theApp, method: "PUT", url: api + "/repos/a/b/pulls/5/merge"},
		"another host":                  {id: writer, method: "GET", url: "https://example.com/user"},
		"a host that ends like GitHub":  {id: writer, method: "GET", url: "https://evilapi.github.com/user"},
		"a host that starts like it":    {id: writer, method: "GET", url: "https://api.github.com.example.com/user"},
		"a write to a download host":    {id: writer, method: "POST", url: "https://codeload.github.com/a/b"},
		"an upload of an unknown kind":  {id: writer, method: "POST", url: "https://uploads.github.com/a"},
		"an upload in Read":             {id: reader, method: "POST", url: "https://uploads.github.com/repos/a/b/releases/5/assets?name=a", body: "a"},
		"an old git host, with a token": {id: writer, method: "GET", url: "https://github.com/a/b"},
	} {
		if code, body := f.ask(t, c.id, c.method, c.url, c.body, c.header...); code != 403 || !strings.Contains(body, "orchestrator") {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	if n := f.hub.count(); n != 0 {
		t.Errorf("GitHub got %d of the refused requests", n)
	}
}

func TestAPISendsWhatItChecked(t *testing.T) {
	f := connectedStart(t)
	body := `{"query":"mutation M { addComment(input: {}) { clientMutationId } }","variables":{"a":"&query=x"},"operationName":"M","extensions":{"persistedQuery":1}}`
	if code, out := f.ask(t, reader, "POST", api+"/graphql", body, "Content-Type", "application/x-www-form-urlencoded", "X-HTTP-Method-Override", "PUT"); code != 200 {
		t.Fatalf("%d %s", code, out)
	}
	req, sent := f.hub.last()
	if strings.Contains(sent, "extensions") || strings.Contains(sent, "&") || !strings.Contains(sent, "addComment") || !strings.Contains(sent, `"operationName":"M"`) {
		t.Errorf("sent %s", sent)
	}
	if got := req.Header.Get("Content-Type"); !strings.HasPrefix(got, "application/json") || req.Header.Get("X-HTTP-Method-Override") != "" {
		t.Errorf("sent as %q, with %v", got, req.Header)
	}
	if code, _ := f.ask(t, writer, "POST", "https://uploads.github.com/repos/a/b/releases/5/assets?name=a", "bytes", "Content-Type", "text/plain"); code != 200 {
		t.Errorf("an upload: %d", code)
	}
	if req, sent := f.hub.last(); sent != "bytes" || req.Header.Get("Content-Type") != "text/plain" || req.ContentLength != 5 {
		t.Errorf("uploaded %q as %q", sent, req.Header.Get("Content-Type"))
	}
}

func TestAPIFollowsNoRedirect(t *testing.T) {
	f := connectedStart(t)
	const away = "https://results.githubusercontent.com/log?sig=1"
	f.hub.answer = answering(302, "", "Location", away, "Set-Cookie", "a=b")
	if code, _ := f.ask(t, reader, "GET", api+"/repos/a/b/actions/jobs/5/logs", ""); code != 302 || f.hub.count() != 1 {
		t.Errorf("answer = %d after %d requests", code, f.hub.count())
	}
	f.hub.answer = answering(200, "log")
	if code, body := f.ask(t, reader, "GET", away, ""); code != 200 || body != "log" {
		t.Errorf("download = %d %s", code, body)
	}
	if req, _ := f.hub.last(); req.Header.Get("Authorization") != "" {
		t.Error("the download host got the token")
	}
}

func TestPasses(t *testing.T) {
	f := connectedStart(t)
	get := func(pass string) int {
		req, _ := http.NewRequest("GET", "http://api.github.com/user", nil)
		if pass != "" {
			req.Header.Set("Authorization", "token "+pass)
		}
		resp, err := f.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	old := f.pass(t, writer)
	if err := f.Grant(t.Context(), writer, f.state); err != nil {
		t.Fatal(err)
	}
	if now := f.pass(t, writer); now == old || get(now) != 200 {
		t.Error("the new pass does not work")
	}
	last := f.pass(t, reader)
	f.Revoke(reader)
	for name, pass := range map[string]string{"none": "", "an unknown one": "abc", "one replaced": old, "one revoked": last, "the token itself": ownersToken} {
		if code := get(pass); code != 403 {
			t.Errorf("%s: %d", name, code)
		}
	}
	if f.Granted(reader) || !f.Granted(writer) {
		t.Error("Granted is wrong")
	}
	if _, err := os.Stat(f.folder(reader)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the files of a revoked thread: %v", err)
	}
}

func TestGHThroughTheGateway(t *testing.T) {
	if _, err := exec.LookPath("gh"); err != nil {
		t.Skip("gh not installed")
	}
	f := connectedStart(t)
	way := f.Way(writer)
	gh := func(args ...string) (string, error) {
		cmd := exec.Command(filepath.Join(way.Bin, "gh"), args...)
		cmd.Dir, cmd.Env = f.state, environ.With(f.env, way.Env...)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := gh("api", "user"); err != nil || !strings.Contains(out, `"ok"`) {
		t.Errorf("gh api user = %s, %v", out, err)
	}
	if out, err := gh("api", "-X", "PUT", "repos/a/b/pulls/5/merge"); err == nil || !strings.Contains(out, "the owner's alone") {
		t.Errorf("a merge = %s, %v", out, err)
	}
	if out, _ := gh("auth", "token"); strings.TrimSpace(out) != f.pass(t, writer) {
		t.Error("gh auth token prints something else than the pass")
	}
	f.Stop()
	os.Remove(f.socket)
	began := time.Now()
	if out, err := gh("api", "user"); err == nil || !strings.Contains(out, "orchestrator is closed") || time.Since(began) > 5*time.Second {
		t.Errorf("with the app closed: %s, %v after %v", out, err, time.Since(began))
	}
}
