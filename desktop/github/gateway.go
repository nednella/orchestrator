package github

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sync"
	"time"

	"github.com/nednella/orchestrator/desktop/internal/network"
	"github.com/nednella/orchestrator/desktop/internal/run"
	"github.com/nednella/orchestrator/internal/atomicfile"
	"github.com/nednella/orchestrator/internal/control"
	"github.com/nednella/orchestrator/internal/thread"
)

var errPass = errors.New("orchestrator does not know this caller: its thread went to sleep, or was started by another run of the app")

// Options is what a Gateway needs from outside.
type Options struct {
	Run      run.Runner // runs the real gh, op and git
	Env      []string   // the app's environment, without a token
	Token    string     // the token the app was started with, "" for none
	StateDir string
	Emit     func(event string, payload any)
}

// Gateway passes the requests of gh and git on to GitHub with the owner's token. Each caller, a thread or the app
// itself, has a pass: random, made anew at each start of the app, in files of its own that only the owner's user can
// read, and good for nothing but this gateway.
type Gateway struct {
	conn     *connection
	run      run.Runner
	env      []string
	dir      string // the callers' files
	socket   string // where gh reaches the app
	upstream http.RoundTripper
	access   func(id string) thread.Access

	opening sync.Mutex
	gitAddr string // where git reaches the app, "" until it is open
	servers []*http.Server

	grants sync.Mutex // one grant at a time, so a caller's files always hold its latest pass
	mu     sync.Mutex
	passes map[[sha256.Size]byte]string // the caller of each pass, by the pass's SHA-256
}

// theApp is the caller that is the app itself.
const theApp = "app"

// New makes the gateway; it reaches nothing before Start.
func New(o Options) *Gateway {
	upstream := http.DefaultTransport.(*http.Transport).Clone()
	upstream.DisableCompression = true // an answer goes back as it came
	return &Gateway{
		conn: newConnection(o.Run, o.Env, o.Token, o.Emit), run: o.Run, env: o.Env, dir: filepath.Join(o.StateDir, "github"),
		socket: filepath.Join(o.StateDir, "gh.sock"), upstream: upstream,
		access: func(string) thread.Access { return thread.Read }, passes: map[[sha256.Size]byte]string{},
	}
}

// Hook sets who says a thread's access, and what runs when a token comes after calls failed for want of one. It comes
// before Start.
func (g *Gateway) Hook(access func(id string) thread.Access, regain func()) {
	g.access, g.conn.regain = access, regain
}

// SetUpstream sends what the gateway passes on to t in place of GitHub, for tests. It comes before Start.
func (g *Gateway) SetUpstream(t http.RoundTripper) { g.upstream = t }

// Start opens the gateway and asks for the token, which it does not wait for. When it cannot open, the status says why
// and Connect tries again.
func (g *Gateway) Start(ctx context.Context) error {
	if err := g.open(); err != nil {
		g.conn.fail(err.Error())
		return err
	}
	go g.conn.connect(ctx)
	return nil
}

// Connect asks for the token again and says how it went. It lasts as long as the 1Password prompt.
func (g *Gateway) Connect(ctx context.Context) Status {
	if err := g.open(); err != nil {
		g.conn.fail(err.Error())
	} else {
		g.conn.connect(ctx)
	}
	return g.conn.now()
}

func (g *Gateway) open() error {
	g.opening.Lock()
	defer g.opening.Unlock()
	if len(g.servers) > 0 {
		return nil
	}
	if err := g.writeCommand(); err != nil {
		return err
	}
	api, err := control.ListenSocket(g.socket)
	if err != nil {
		return err
	}
	git, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		api.Close()
		return fmt.Errorf("opening the port for git: %w", err)
	}
	g.mu.Lock()
	g.gitAddr = git.Addr().String()
	clear(g.passes) // the files of any made before this name no port, so their threads get new ones
	g.mu.Unlock()
	if err := g.grant(theApp, nil); err != nil {
		api.Close()
		git.Close()
		return err
	}
	g.serve(api, g.serveAPI)
	g.serve(git, g.serveGit)
	return nil
}

func (g *Gateway) serve(ln net.Listener, handler http.HandlerFunc) {
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	g.servers = append(g.servers, srv)
	go func() {
		if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			log.Printf("orchestrator: the way to GitHub closed: %v", err)
		}
	}()
}

// Stop closes the gateway: gh and git in the threads fail from then on, until the app starts again.
func (g *Gateway) Stop() {
	g.opening.Lock()
	defer g.opening.Unlock()
	for _, srv := range g.servers {
		srv.Close()
	}
}

// Way is how a caller reaches GitHub. Env goes into its environment, Bin first on its PATH, and Shell is a script its
// agent's shell runs first.
type Way struct {
	Env   []string
	Bin   string
	Shell string
}

// Way is the way of the thread id, which works while the thread has a pass.
func (g *Gateway) Way(id string) Way {
	dir := g.folder(id)
	return Way{Env: append(ghEnv(dir), g.gitEnv(dir)...), Bin: filepath.Join(g.dir, "bin"), Shell: filepath.Join(dir, shellFile)}
}

// Grant makes the thread's pass, in place of any it had. dir is the folder it works in.
func (g *Gateway) Grant(ctx context.Context, id, dir string) error {
	return g.grant(id, g.ownersOf(ctx, dir))
}

func (g *Gateway) grant(id string, owners []string) error {
	g.grants.Lock()
	defer g.grants.Unlock()
	raw := make([]byte, 32)
	rand.Read(raw)
	pass := base64.RawURLEncoding.EncodeToString(raw)
	dir := g.folder(id)
	for name, text := range g.files(pass, owners) {
		if err := atomicfile.Write(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			return fmt.Errorf("saving the GitHub pass: %w", err)
		}
	}
	g.void(id)
	g.mu.Lock()
	g.passes[sha256.Sum256([]byte(pass))] = id
	g.mu.Unlock()
	return nil
}

// Granted says whether the thread has a pass.
func (g *Gateway) Granted(id string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, caller := range g.passes {
		if caller == id {
			return true
		}
	}
	return false
}

// Revoke makes the thread's pass void and removes its files.
func (g *Gateway) Revoke(id string) {
	g.grants.Lock()
	defer g.grants.Unlock()
	g.void(id)
	if err := os.RemoveAll(g.folder(id)); err != nil {
		log.Printf("orchestrator: removing the GitHub pass of thread %s: %v", id, err)
	}
}

func (g *Gateway) void(id string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for sum, caller := range g.passes {
		if caller == id {
			delete(g.passes, sum)
		}
	}
}

// folder holds the caller's files. A thread's random token names it.
func (g *Gateway) folder(id string) string { return filepath.Join(g.dir, path.Base(id)) }

// mayWrite says whether the caller with this pass may write to GitHub, and ok whether there is such a caller. A
// thread's access is looked up at each request, since the owner may change it.
func (g *Gateway) mayWrite(pass string) (write, ok bool) {
	g.mu.Lock()
	id, ok := g.passes[sha256.Sum256([]byte(pass))]
	g.mu.Unlock()
	if !ok || id == theApp {
		return ok, ok
	}
	access := g.access(id)
	return access == thread.Supervised || access == thread.Full, true
}

// Runner is r for the app's own calls: gh, and a git command that talks to a remote, go through the gateway. A gh call
// fails with ErrNotConnected while there is no token.
func (g *Gateway) Runner(r run.Runner) run.Runner {
	return func(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
		ctx, err := g.own(ctx, dir, name, args)
		if err != nil {
			return nil, err
		}
		return r(ctx, dir, name, args...)
	}
}

// Streamer is s for the app's own calls, as Runner is r.
func (g *Gateway) Streamer(s run.Streamer) run.Streamer {
	return func(ctx context.Context, dir, name string, args ...string) (io.ReadCloser, error) {
		ctx, err := g.own(ctx, dir, name, args)
		if err != nil {
			return nil, err
		}
		return s(ctx, dir, name, args...)
	}
}

func (g *Gateway) own(ctx context.Context, dir, name string, args []string) (context.Context, error) {
	switch {
	case name == "gh":
		if err := g.conn.ready(ctx); err != nil {
			return ctx, err
		}
		return run.WithEnv(ctx, ghEnv(g.folder(theApp))...), nil
	case name == "git" && network.TalksToRemote(args):
		return run.WithEnv(ctx, g.gitEnv(g.folder(theApp), g.ownersOf(ctx, dir)...)...), nil
	}
	return ctx, nil
}
