package github

import (
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nednella/orchestrator/internal/environ"
	"github.com/nednella/orchestrator/internal/gittest"
)

// repositories serves the bare repositories under root as github.com does, to the owner's token only.
func repositories(t *testing.T, root string) func(*http.Request) *http.Response {
	t.Helper()
	backend := filepath.Join(gittest.Run(t, root, "--exec-path"), "git-http-backend")
	if _, err := os.Stat(backend); err != nil {
		t.Skip("git has no http-backend")
	}
	handler := &cgi.Handler{Path: backend, Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1", "REMOTE_USER=owner"}}
	return func(r *http.Request) *http.Response {
		if _, pass, _ := r.BasicAuth(); r.URL.Scheme != "https" || r.URL.Host != "github.com" || pass != ownersToken {
			return answering(401, "")(r)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		resp := w.Result()
		resp.Request = r
		return resp
	}
}

type gitFixture struct {
	*fixture
	work   string
	origin string
}

func newGitFixture(t *testing.T, address string) *gitFixture {
	t.Helper()
	f := connectedStart(t)
	root, work := t.TempDir(), t.TempDir()
	origin := filepath.Join(root, "acme", "widgets.git")
	gittest.Run(t, root, "init", "--bare", origin)
	gittest.Run(t, work, "init")
	gittest.Run(t, work, "commit", "--allow-empty", "-m", "first")
	gittest.Run(t, work, "remote", "add", "origin", address)
	f.hub.answer = repositories(t, root)
	for _, id := range []string{reader, writer} {
		if err := f.Grant(t.Context(), id, work); err != nil {
			t.Fatal(err)
		}
	}
	return &gitFixture{fixture: f, work: work, origin: origin}
}

func (f *gitFixture) git(id string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = f.work, environ.With(gittest.Env(), f.Way(id).Env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestGitThroughTheGateway(t *testing.T) {
	for _, address := range []string{"git@github.com:acme/widgets.git", "https://github.com/acme/widgets", "ssh://git@github.com/acme/widgets.git"} {
		t.Run(address, func(t *testing.T) {
			f := newGitFixture(t, address)
			if out, err := f.git(reader, "push", "origin", "main"); err == nil || !strings.Contains(out, "a thread with Read access only reads") {
				t.Errorf("a push of a Read thread = %s, %v", out, err)
			}
			if out, err := f.git(writer, "push", "origin", "main"); err != nil {
				t.Fatalf("a push: %s, %v", out, err)
			}
			head := gittest.Run(t, f.work, "rev-parse", "HEAD")
			if got := gittest.Run(t, f.origin, "rev-parse", "main"); got != head {
				t.Errorf("origin is at %s, want %s", got, head)
			}
			if out, err := f.git(reader, "ls-remote", "origin", "main"); err != nil || !strings.HasPrefix(out, head) {
				t.Errorf("ls-remote = %s, %v", out, err)
			}
			if out, err := f.git(reader, "fetch", "origin"); err != nil {
				t.Errorf("a fetch: %s, %v", out, err)
			}
			if out, _ := f.git(writer, "remote", "-v"); strings.Contains(out, f.pass(t, writer)) || strings.Contains(out, ownersToken) {
				t.Errorf("remote -v shows a secret: %s", out)
			}
			f.noToken(t)
		})
	}
}

// The owner's own rule for git@github.com: is as long as the general one and comes first, so the owner of the remote
// needs a rule of its own.
func TestGitWinsOverTheOwnersRules(t *testing.T) {
	f := newGitFixture(t, "git@github.com:acme/widgets.git")
	config := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(config, []byte("[url \"git@work:\"]\n\tinsteadOf = git@github.com:\n\tinsteadOf = https://github.com/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	if out, err := f.git(reader, "ls-remote", "--get-url", "origin"); err != nil || strings.TrimSpace(out) != f.gitBase()+"acme/widgets.git" {
		t.Errorf("the address = %s, %v", out, err)
	}
}

// The owner's git sends every SSH address of github.com to https, which is as long a rule as the general one and comes
// first. A thread also works in a clone of another project, whose owner is in none of its own remotes.
func TestGitInACloneOfAnotherProject(t *testing.T) {
	f := newGitFixture(t, "git@github.com:acme/widgets.git")
	home, other := t.TempDir(), t.TempDir()
	config := "[url \"https://github.com/\"]\n\tinsteadOf = git@github.com:\n\tinsteadOf = ssh://git@github.com/\n"
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	gittest.Run(t, other, "init")
	gittest.Run(t, other, "remote", "add", "origin", "git@github.com:globex/gadgets.git")
	f.others = []string{t.TempDir(), other} // the first is no repository
	if err := f.Grant(t.Context(), writer, f.work); err != nil {
		t.Fatal(err)
	}
	env := environ.With(environ.Without(gittest.Env(), "GIT_CONFIG_GLOBAL"), append(f.Way(writer).Env, "HOME="+home, "XDG_CONFIG_HOME="+home)...)
	for address, want := range map[string]string{
		"git@github.com:globex/gadgets.git":       f.gitBase() + "globex/gadgets.git",
		"ssh://git@github.com/globex/gadgets.git": f.gitBase() + "globex/gadgets.git",
		"https://github.com/globex/gadgets":       f.gitBase() + "globex/gadgets",
		"git@github.com:acme/widgets.git":         f.gitBase() + "acme/widgets.git",
		"git@github.com:initech/other.git":        "https://github.com/initech/other.git", // the owner's rules are read: an owner of no project goes by them
	} {
		cmd := exec.Command("git", "ls-remote", "--get-url", address)
		cmd.Dir, cmd.Env = t.TempDir(), env
		if out, err := cmd.CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != want {
			t.Errorf("%s goes to %s, %v, want %s", address, out, err, want)
		}
	}
}

func TestTheAppsOwnGit(t *testing.T) {
	f := newGitFixture(t, "git@github.com:acme/widgets.git")
	r := f.Runner(commands{}.run)
	if _, err := r(t.Context(), f.work, "git", "push", "--quiet", "origin", "main"); err != nil {
		t.Errorf("a push: %v", err)
	}
	if _, err := r(t.Context(), f.work, "git", "fetch", "origin"); err != nil {
		t.Errorf("a fetch: %v", err)
	}
}

func TestGitRefuses(t *testing.T) {
	f := connectedStart(t)
	base := "http://" + f.gitAddr
	ask := func(method, address, host string) (int, http.Header) {
		req, _ := http.NewRequest(method, base+address, nil)
		req.Header.Set("Authorization", "Bearer "+f.pass(t, writer))
		if host != "" {
			req.Host = host
		}
		resp, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode, resp.Header
	}
	for _, c := range []struct{ method, address, host string }{
		{"GET", "/acme/widgets/info/refs?service=git-upload-archive", ""},
		{"GET", "/acme/widgets/info/refs", ""},
		{"GET", "/acme/widgets/settings", ""},
		{"GET", "/acme/../info/refs?service=git-upload-pack", ""},
		{"GET", "/login/oauth/access_token", ""},
		{"GET", "/acme/widgets/git-receive-pack", ""},
		{"POST", "/acme/widgets/info/refs?service=git-upload-pack", ""},
		{"GET", "/acme/widgets/info/refs?service=git-upload-pack", "example.com"},
	} {
		if code, _ := ask(c.method, c.address, c.host); code != 403 && code != 404 {
			t.Errorf("%s %s: %d", c.method, c.address, code)
		}
	}
	if n := f.hub.count(); n != 0 {
		t.Fatalf("GitHub got %d of the refused requests", n)
	}

	const refs = "/acme/widgets/info/refs?service=git-upload-pack"
	for _, away := range []string{"https://example.com/acme/widgets.git/info/refs", "http://github.com/acme/widgets.git/info/refs", "https://github.com.example.com/a"} {
		f.hub.answer = answering(301, "", "Location", away)
		if code, header := ask("GET", refs, ""); code != 502 || header.Get("Location") != "" {
			t.Errorf("sent on to %s: %d %s", away, code, header.Get("Location"))
		}
	}
	f.hub.answer = answering(301, "", "Location", "https://github.com/acme/gadgets.git/info/refs?service=git-upload-pack")
	if code, header := ask("GET", refs, ""); code != 301 || header.Get("Location") != base+"/acme/gadgets.git/info/refs?service=git-upload-pack" {
		t.Errorf("a renamed repository: %d %s", code, header.Get("Location"))
	}
	f.hub.answer = answering(401, "", "Www-Authenticate", "Basic")
	if code, header := ask("GET", refs, ""); code != 403 || header.Get("Www-Authenticate") != "" {
		t.Errorf("a refused token: %d", code)
	}
}
