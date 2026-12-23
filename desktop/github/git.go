package github

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

const gitHost = "github.com"

// gitPath is a request of git's HTTP protocol: the repository, then what is asked of it.
var gitPath = regexp.MustCompile(`^/([\w-]+)/([\w.-]+?)(?:\.git)?/(info/refs|git-upload-pack|git-receive-pack)$`)

var gitSent = []string{"Accept", "Accept-Encoding", "Content-Encoding", "Content-Type", "Git-Protocol", "User-Agent"}

// serveGit is github.com for git, on a loopback port: the git config of each caller sends github.com's addresses here,
// with its pass (gitConfig). It takes nothing but a fetch and a push.
func (g *Gateway) serveGit(w http.ResponseWriter, r *http.Request) {
	refuse := func(code int, text string) { http.Error(w, text, code) }
	parts := gitPath.FindStringSubmatch(r.URL.EscapedPath())
	if r.Host != g.gitHere() || parts == nil || strings.Trim(parts[2], ".") == "" {
		refuse(http.StatusNotFound, "orchestrator passes only a git fetch and a git push of a repository on to GitHub")
		return
	}
	service, query, method := parts[3], "", http.MethodPost
	refs := service == "info/refs"
	if refs {
		service, method = r.URL.Query().Get("service"), http.MethodGet
		query = "service=" + service
	}
	if r.Method != method || service != "git-upload-pack" && service != "git-receive-pack" {
		refuse(http.StatusForbidden, "orchestrator does not know this git request")
		return
	}
	write, ok := g.mayWrite(bearer(r))
	if !ok {
		refuse(http.StatusForbidden, errPass.Error())
		return
	}
	if service == "git-receive-pack" && !write {
		refuse(http.StatusForbidden, "orchestrator refuses this push: a thread with Read access only reads from GitHub")
		return
	}
	token, err := g.conn.tokenNow(r.Context())
	if err != nil {
		refuse(http.StatusForbidden, err.Error())
		return
	}
	target := url.URL{Scheme: "https", Host: gitHost, Path: "/" + parts[1] + "/" + parts[2] + ".git/" + parts[3], RawQuery: query}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, target.String(), r.Body)
	if err != nil {
		refuse(http.StatusBadRequest, err.Error())
		return
	}
	req.ContentLength = r.ContentLength
	copyHeaders(req, r, gitSent)
	req.SetBasicAuth("x-access-token", token)
	resp, err := g.send(req, refs)
	if err != nil {
		refuse(http.StatusBadGateway, err.Error())
		return
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		// git would ask for a login on a 401.
		refuse(http.StatusForbidden, "GitHub refused the app's token for "+parts[1]+"/"+parts[2])
		return
	case resp.StatusCode >= 300 && resp.StatusCode < 400 && resp.StatusCode != http.StatusNotModified:
		// A renamed repository sends git to its new name, which it reaches through here too. The token goes nowhere else.
		to, err := resp.Location()
		if err != nil || to.Scheme != "https" || !strings.EqualFold(to.Host, gitHost) {
			refuse(http.StatusBadGateway, "GitHub sent git on to an address orchestrator does not follow")
			return
		}
		resp.Header.Set("Location", g.gitBase()+strings.TrimPrefix(to.RequestURI(), "/"))
	}
	giveBack(w, resp)
}
