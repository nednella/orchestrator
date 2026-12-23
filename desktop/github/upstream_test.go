package github

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// relay is the network between the app and GitHub: a TCP port in front of an HTTP/2 server.
type relay struct {
	net.Listener
	to     string
	mu     sync.Mutex
	conns  []*net.TCPConn // the app's ends
	silent chan struct{}  // closed once the connections made until then go silent
}

func (r *relay) serve() {
	for {
		conn, err := r.Accept()
		if err != nil {
			return
		}
		server, err := net.Dial("tcp", r.to)
		if err != nil {
			conn.Close()
			return
		}
		r.mu.Lock()
		r.conns = append(r.conns, conn.(*net.TCPConn))
		silent := r.silent
		r.mu.Unlock()
		pipe := func(to, from net.Conn) {
			buf := make([]byte, 32<<10)
			for {
				n, err := from.Read(buf)
				select {
				case <-silent:
					return
				default:
				}
				if err != nil {
					to.Close()
					return
				}
				to.Write(buf[:n])
			}
		}
		go pipe(server, conn)
		go pipe(conn, server)
	}
}

// reset ends every connection as a peer does that forgot it.
func (r *relay) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, conn := range r.conns {
		conn.SetLinger(0)
		conn.Close()
	}
	r.conns = nil
}

// silence leaves every connection open and passes nothing more on.
func (r *relay) silence() {
	r.mu.Lock()
	defer r.mu.Unlock()
	close(r.silent)
	r.silent = make(chan struct{})
}

// hub is a GitHub behind a relay. onRequest runs once, when the next request arrives, which then gets no answer.
type hub struct {
	*relay
	mu        sync.Mutex
	bodies    []string
	protocols []string
	onRequest func()
}

func (h *hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	h.mu.Lock()
	h.bodies, h.protocols = append(h.bodies, string(body)), append(h.protocols, r.Proto)
	fault := h.onRequest
	h.onRequest = nil
	h.mu.Unlock()
	if fault != nil {
		fault()
		<-r.Context().Done()
		return
	}
	io.WriteString(w, `{"ok":true}`)
}

// next forgets the requests so far, and sets what the next one meets.
func (h *hub) next(fault func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.bodies, h.onRequest = nil, fault
}

func (h *hub) got() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.bodies
}

func behindARelay(t *testing.T) (*fixture, *hub) {
	t.Helper()
	h := &hub{}
	server := httptest.NewUnstartedServer(h)
	server.EnableHTTP2 = true
	server.StartTLS()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h.relay = &relay{Listener: ln, to: server.Listener.Addr().String(), silent: make(chan struct{})}
	go h.serve()
	t.Cleanup(func() {
		ln.Close()
		h.reset()
		server.CloseClientConnections()
		server.Close()
	})

	upstream := newUpstream(100*time.Millisecond, 500*time.Millisecond)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	upstream.Proxy, upstream.TLSClientConfig = nil, &tls.Config{RootCAs: roots, ServerName: "example.com"}
	upstream.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "tcp", ln.Addr().String())
	}
	f := connectedStart(t)
	f.SetUpstream(upstream)
	return f, h
}

func TestALostConnection(t *testing.T) {
	f, h := behindARelay(t)
	gh := func(method, path, body string) func(*testing.T) (int, string) {
		return func(t *testing.T) (int, string) { return f.ask(t, writer, method, api+path, body) }
	}
	git := func(method, path string) func(*testing.T) (int, string) {
		return func(t *testing.T) (int, string) {
			req, _ := http.NewRequest(method, f.gitBase()+path, strings.NewReader(""))
			req.Header.Set("Authorization", "Bearer "+f.pass(t, writer))
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			out, _ := io.ReadAll(resp.Body)
			return resp.StatusCode, string(out)
		}
	}
	const reset, silent = "connection reset by peer", "client connection lost"
	for _, c := range []struct {
		name  string
		fault string
		reads bool
		ask   func(*testing.T) (int, string)
	}{
		{"a REST read", reset, true, gh("GET", "/user", "")},
		{"a GraphQL query", reset, true, gh("POST", "/graphql", `{"query":"query Q { viewer { login } }","variables":{"a":1}}`)},
		{"git's list of refs", reset, true, git("GET", "a/b/info/refs?service=git-upload-pack")},
		{"a GraphQL query", silent, true, gh("POST", "/graphql", `{"query":"{ viewer { login } }"}`)},
		{"a REST write", reset, false, gh("POST", "/repos/a/b/issues/5/comments", `{"body":"a"}`)},
		{"a mutation", reset, false, gh("POST", "/graphql", `{"query":"mutation { addComment(input: {}) { clientMutationId } }"}`)},
		{"a mutation after a query", reset, false, gh("POST", "/graphql", `{"query":"query Q { viewer { login } } mutation M { addComment(input: {}) { clientMutationId } }"}`)},
		{"a push", reset, false, git("POST", "a/b/git-receive-pack")},
		{"a mutation", silent, false, gh("POST", "/graphql", `{"query":"mutation { addComment(input: {}) { clientMutationId } }"}`)},
	} {
		t.Run(c.name+", "+c.fault, func(t *testing.T) {
			h.next(nil)
			if code, out := c.ask(t); code != 200 { // leaves a connection in the pool
				t.Fatalf("before the fault: %d %s", code, out)
			}
			fault := h.reset
			if c.fault == silent {
				fault = h.silence
			}
			h.next(fault)
			code, out := c.ask(t)
			got := h.got()
			if c.reads {
				if code != 200 || len(got) != 2 || got[0] != got[1] {
					t.Errorf("%d %s after the requests %q, want an answer to the same request sent again", code, out, got)
				}
				return
			}
			if code != 502 || !strings.Contains(out, c.fault) || len(got) != 1 {
				t.Errorf("%d %s after the requests %q, want one request and %q", code, out, got, c.fault)
			}
			if code, out := c.ask(t); code != 200 {
				t.Errorf("the next request: %d %s", code, out)
			}
		})
	}
	for _, protocol := range h.protocols {
		if protocol != "HTTP/2.0" {
			t.Fatalf("a request came over %s, so this tests no HTTP/2 connection", protocol)
		}
	}
}

func TestAReadIsNotSentAgainForACallerThatLeft(t *testing.T) {
	f, h := behindARelay(t)
	ctx, leave := context.WithCancel(t.Context())
	h.next(leave)
	req, err := http.NewRequestWithContext(ctx, "POST", api+"/graphql", bytes.NewReader([]byte("{}")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.send(req, true); err == nil {
		t.Error("the caller that left got an answer")
	}
	if got := h.got(); len(got) != 1 {
		t.Errorf("GitHub got %d requests, want 1", len(got))
	}
}

func TestAReadThatReachesNoServerIsTriedOnce(t *testing.T) {
	f, h := behindARelay(t)
	dials := 0
	f.upstream.(*http.Transport).DialContext = func(context.Context, string, string) (net.Conn, error) {
		dials++
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: context.DeadlineExceeded}
	}
	if code, out := f.ask(t, reader, "GET", api+"/user", ""); code != 502 || !strings.Contains(out, "dial tcp") {
		t.Errorf("answer = %d %s", code, out)
	}
	if dials != 1 || len(h.got()) != 0 {
		t.Errorf("%d dials", dials)
	}
}
