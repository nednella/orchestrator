package github

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

const (
	apiHost    = "api.github.com"
	uploadHost = "uploads.github.com"
	// maxBody bounds a request the rules read whole.
	maxBody = 16 << 20
)

// downloads says whether host is one GitHub's API sends a download on to: the logs and artifacts of a run, the assets of
// a release and a repository's archives. Their addresses are signed, so they get no token.
func downloads(host string) bool {
	return host == "codeload.github.com" || strings.HasSuffix(host, ".githubusercontent.com") || strings.HasSuffix(host, ".blob.core.windows.net")
}

// sent are the headers passed on to the API. Any other stays out: X-HTTP-Method-Override, for one, would have GitHub
// read another method than the rules did.
var sent = []string{"Accept", "Accept-Encoding", "Content-Type", "If-Modified-Since", "If-None-Match", "Range", "Time-Zone", "User-Agent", "X-Github-Api-Version", "Graphql-Features"}

// unsent are the headers of an answer that are the connection's own, or a session's.
var unsent = []string{"Connection", "Keep-Alive", "Transfer-Encoding", "Set-Cookie"}

// serveAPI answers gh, which its config sends to the app's socket (http_unix_socket) in plain HTTP whatever the host.
func (g *Gateway) serveAPI(w http.ResponseWriter, r *http.Request) {
	host := strings.ToLower(strings.TrimSuffix(r.Host, ":443"))
	// GraphQL is no read, whatever its method: its document may hold a mutation.
	reads := (r.Method == http.MethodGet || r.Method == http.MethodHead) && !strings.HasPrefix(r.URL.Path, "/graphql")
	target := url.URL{Scheme: "https", Host: host, Path: r.URL.Path, RawPath: r.URL.RawPath, RawQuery: r.URL.RawQuery}
	if downloads(host) && reads {
		g.pass(w, r, target, nil, "", true)
		return
	}
	if host != apiHost && host != uploadHost {
		tell(w, http.StatusForbidden, "orchestrator sends gh to github.com only, not to "+host)
		return
	}
	write, ok := g.mayWrite(bearer(r))
	if !ok {
		tell(w, http.StatusForbidden, errPass.Error())
		return
	}
	var body io.Reader
	if !reads {
		var err error
		if body, reads, err = check(r, host, write); err != nil {
			tell(w, http.StatusForbidden, err.Error())
			return
		}
	}
	token, err := g.conn.tokenNow(r.Context())
	if err != nil {
		tell(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	g.pass(w, r, target, body, token, reads)
}

// check is the body of a request the caller may make, and whether it only reads, as a GraphQL query does. The rules
// read the body of an API call whole, and an upload goes on as it comes.
func check(r *http.Request, host string, write bool) (body io.Reader, reads bool, err error) {
	path := r.URL.EscapedPath()
	if host == uploadHost {
		_, err := checkREST(uploads, r.Method, path, nil, write)
		return r.Body, false, err
	}
	if r.URL.RawQuery != "" {
		return nil, false, errNotListed("a write with a query in its address")
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil {
		return nil, false, err
	}
	if len(data) > maxBody {
		return nil, false, errors.New("orchestrator refuses this: the request is too large")
	}
	if path != "/graphql" {
		data, err = checkREST(restWrites, r.Method, path, data, write)
		return bytes.NewReader(data), false, err
	}
	if r.Method != http.MethodPost {
		return nil, false, errNotListed(r.Method + " " + path)
	}
	// Written again from what was read, and as JSON whatever the caller called it, so GitHub sees the document the rules
	// saw and no second one under another key.
	var asked map[string]json.RawMessage
	var doc string
	if json.Unmarshal(data, &asked) != nil || json.Unmarshal(asked["query"], &doc) != nil {
		return nil, false, errGraphQL
	}
	if err := checkGraphQL(doc, write); err != nil {
		return nil, false, err
	}
	data, err = json.Marshal(map[string]any{"query": doc, "variables": asked["variables"], "operationName": asked["operationName"]})
	return bytes.NewReader(data), onlyReads(doc), err
}

// pass sends the request on to target, with the token unless it is "", and the answer back. It follows no redirect:
// gh does, with a new request that is checked like any other. reads says that the request changes nothing.
func (g *Gateway) pass(w http.ResponseWriter, r *http.Request, target url.URL, body io.Reader, token string, reads bool) {
	req, err := http.NewRequestWithContext(r.Context(), r.Method, target.String(), body)
	if err != nil {
		tell(w, http.StatusBadRequest, err.Error())
		return
	}
	if body == r.Body {
		req.ContentLength = r.ContentLength
	}
	copyHeaders(req, r, sent)
	if target.Host == apiHost && body != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	if token != "" {
		req.Header.Set("Authorization", "token "+token)
	}
	resp, err := g.send(req, reads)
	if err != nil {
		tell(w, http.StatusBadGateway, err.Error())
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized && token != "" {
		g.conn.refused(token)
		tell(w, http.StatusServiceUnavailable, notConnected{reasonExpired}.Error())
		return
	}
	giveBack(w, resp)
}

func copyHeaders(to, from *http.Request, names []string) {
	for _, name := range names {
		if values := from.Header.Values(name); len(values) > 0 {
			to.Header[name] = values
		}
	}
}

func giveBack(w http.ResponseWriter, resp *http.Response) {
	for name, values := range resp.Header {
		if !slices.Contains(unsent, name) {
			w.Header()[name] = values
		}
	}
	w.WriteHeader(resp.StatusCode)
	if _, err := io.Copy(flushing{w}, resp.Body); err != nil {
		log.Printf("orchestrator: passing on an answer of GitHub: %v", err)
	}
}

// flushing sends each piece at once: a git fetch shows its progress while it runs.
type flushing struct{ w http.ResponseWriter }

func (f flushing) Write(p []byte) (int, error) {
	n, err := f.w.Write(p)
	if flusher, ok := f.w.(http.Flusher); ok {
		flusher.Flush()
	}
	return n, err
}

// tell answers as GitHub's API does an error, so gh prints message.
func tell(w http.ResponseWriter, code int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"message": message})
}

// bearer is the pass in the request's Authorization header, whatever scheme goes before it.
func bearer(r *http.Request) string {
	_, pass, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	return strings.TrimSpace(pass)
}
