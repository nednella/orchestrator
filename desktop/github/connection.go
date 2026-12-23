// Package github is the app's one way to GitHub. The app reads the owner's token once, when it starts, and keeps it in
// memory only. gh and git, the app's own and the threads', send their requests to the app (api.go, git.go), which
// checks each one, adds the token and passes it on. So no other program ever holds the token.
package github

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nednella/orchestrator/desktop/internal/run"
	"github.com/nednella/orchestrator/internal/environ"
	"github.com/nednella/orchestrator/internal/util"
)

// TokenVars are the variables gh takes a token from.
var TokenVars = []string{"GH_TOKEN", "GITHUB_TOKEN"}

// TakeToken is the token env holds, "" for none, and env without it: the app passes its environment on to what it
// starts.
func TakeToken(env []string) (token string, rest []string) {
	for _, name := range TokenVars {
		if token == "" {
			token = environ.Get(env, name)
		}
	}
	return token, environ.Without(env, TokenVars...)
}

// Status is the payload of the github event. Reason says why the app is not connected, in a sentence for the owner.
type Status struct {
	State  string `json:"state"` // connecting, connected or missing
	Reason string `json:"reason"`
}

const (
	connecting = "connecting"
	connected  = "connected"
	missing    = "missing"
)

const (
	keychainWait = 10 * time.Second
	// approvalWait is how long the owner has to approve the 1Password prompt.
	approvalWait = 2 * time.Minute
	// defaultPatience is how long a call waits for a token that is on its way: less than a gh call may take.
	defaultPatience = 10 * time.Second
)

const (
	reasonWaiting  = "1Password waits for your approval."
	reasonTimedOut = "Nobody answered the 1Password prompt within 2 minutes."
	reasonRefused  = "The 1Password prompt was refused."
	reasonNoPrompt = "1Password could not show its prompt. The Mac may be locked."
	reasonExpired  = "GitHub no longer accepts the token. It may have expired."
	reasonNoOp     = "gh is not logged in, and the 1Password command line tool, op, is not installed."
	reasonNoPlugin = "gh is not logged in, and its 1Password plugin is not set up. Run op plugin init gh in a terminal."
	reasonOff      = "ORCHESTRATOR_GITHUB=off turns GitHub off for this run."
)

// ErrNotConnected is wrapped by every failure that comes from the app having no token.
var ErrNotConnected = errors.New("GitHub is not connected")

type notConnected struct{ reason string }

func (e notConnected) Error() string { return ErrNotConnected.Error() + ": " + e.reason }
func (e notConnected) Unwrap() error { return ErrNotConnected }

// connection holds the token.
type connection struct {
	run      run.Runner
	home     string // holds the settings of op
	off      bool
	emit     func(event string, payload any)
	patience time.Duration

	mu     sync.Mutex
	token  string
	given  string // the token the app's own environment held, used once
	status Status
	asked  chan struct{} // closed once the owner is asked, or the token came without
	settle chan struct{} // closed once the token came or did not
	busy   bool          // a connect runs
	missed bool          // a call failed for want of a token since the app was last connected
	regain func()        // runs when a token comes after such a call
}

func newConnection(r run.Runner, env []string, given string, emit func(string, any)) *connection {
	return &connection{
		run: r, home: environ.Get(env, "HOME"), given: given, off: environ.Get(env, "ORCHESTRATOR_GITHUB") == "off",
		emit: emit, patience: defaultPatience, status: Status{State: connecting}, asked: make(chan struct{}), settle: make(chan struct{}), regain: func() {},
	}
}

// connect asks for the token, unless a connect already runs. It may take as long as the owner takes to approve.
func (c *connection) connect(ctx context.Context) {
	c.mu.Lock()
	if c.busy {
		c.mu.Unlock()
		return
	}
	c.busy = true
	if c.status.State != connecting {
		c.status, c.asked, c.settle = Status{State: connecting}, make(chan struct{}), make(chan struct{})
	}
	given, asked := c.given, sync.OnceFunc(func() { close(c.asked) })
	c.given = ""
	status := c.status
	c.mu.Unlock()
	c.emit("github", status)

	token, reason := c.ask(ctx, given, asked)
	asked()

	c.mu.Lock()
	c.busy, c.token = false, token
	c.status = Status{State: connected}
	if token == "" {
		c.status = Status{State: missing, Reason: reason}
	}
	status = c.status
	close(c.settle)
	regained := token != "" && c.missed
	if regained {
		c.missed = false
	}
	c.mu.Unlock()
	c.emit("github", status)
	if regained {
		c.regain()
	}
}

// ask is the token, or why there is none. It runs prompts just before the 1Password prompt.
func (c *connection) ask(ctx context.Context, given string, prompts func()) (token, reason string) {
	if c.off {
		return "", reasonOff
	}
	if valid(given) {
		return given, ""
	}
	if token, err := c.read(ctx, keychainWait, "gh", "auth", "token", "--hostname", "github.com"); err == nil {
		return token, ""
	}
	account, reference, err := c.pluginItem()
	if err != nil {
		return "", reasonNoPlugin
	}
	prompts()
	// Not op plugin run: it puts the token in the environment of gh, which every process of the owner's user can read.
	token, err = c.read(ctx, approvalWait, "op", "read", "--account", account, reference)
	if err != nil {
		return "", why(err)
	}
	return token, ""
}

// pluginItem is where the 1Password plugin for gh keeps the token: the account, and op's reference to the item's field.
func (c *connection) pluginItem() (account, reference string, err error) {
	data, err := os.ReadFile(filepath.Join(c.home, ".config", "op", "plugins", "gh.json"))
	if err != nil {
		return "", "", err
	}
	var plugin struct {
		Account     string `json:"account_id"`
		Credentials []struct {
			Vault string `json:"vault_id"`
			Item  string `json:"item_id"`
		} `json:"credentials"`
	}
	if err := json.Unmarshal(data, &plugin); err != nil {
		return "", "", err
	}
	if plugin.Account == "" || len(plugin.Credentials) == 0 {
		return "", "", errors.New("the 1Password plugin for gh names no item")
	}
	item := plugin.Credentials[0]
	return plugin.Account, "op://" + item.Vault + "/" + item.Item + "/token", nil
}

var errNoToken = errors.New("no token came back")

func (c *connection) read(ctx context.Context, limit time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	out, err := c.run(ctx, c.home, name, args...)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(out))
	if !valid(token) {
		return "", errNoToken
	}
	return token, nil
}

var tokenForm = regexp.MustCompile(`^[A-Za-z0-9_.-]{20,}$`)

func valid(token string) bool { return tokenForm.MatchString(token) }

// why is the reason op gave no token. op has no exit codes for its failures, so it goes by what op says.
func why(err error) string {
	msg := strings.ToLower(err.Error())
	says := func(words ...string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(msg, w) })
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded), says("timeout", "timed out"):
		return reasonTimedOut
	case errors.Is(err, exec.ErrNotFound):
		return reasonNoOp
	case says("dismissed", "denied", "cancel"):
		return reasonRefused
	case says("prompterror"):
		return reasonNoPrompt
	}
	return "1Password gave no token: " + util.FirstLine(err.Error())
}

// tokenNow is the token. While it is on its way a thread's call waits for it, for a time: the owner may be away.
func (c *connection) tokenNow(ctx context.Context) (string, error) {
	c.mu.Lock()
	settled := c.settle
	c.mu.Unlock()
	return c.tokenAfter(ctx, settled)
}

// ready says whether there is a token, for a call of the app's own. It waits for the login of gh and not for the owner:
// the window waits for some of these calls.
func (c *connection) ready(ctx context.Context) error {
	c.mu.Lock()
	asked := c.asked
	c.mu.Unlock()
	_, err := c.tokenAfter(ctx, asked)
	return err
}

func (c *connection) tokenAfter(ctx context.Context, ready <-chan struct{}) (string, error) {
	select {
	case <-ready:
	case <-ctx.Done():
	case <-time.After(c.patience):
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" {
		return c.token, nil
	}
	c.missed = true
	reason := c.status.Reason
	if c.status.State == connecting {
		reason = reasonWaiting
	}
	return "", notConnected{reason}
}

// fail says no token can come, while no connect runs.
func (c *connection) fail(reason string) {
	c.mu.Lock()
	if c.status.State == connecting {
		close(c.asked)
		close(c.settle)
	}
	c.status = Status{State: missing, Reason: reason}
	status := c.status
	c.mu.Unlock()
	c.emit("github", status)
}

// refused drops the token GitHub refused, unless a newer one took its place.
func (c *connection) refused(token string) {
	c.mu.Lock()
	if c.token != token {
		c.mu.Unlock()
		return
	}
	c.token, c.missed = "", true
	c.status = Status{State: missing, Reason: reasonExpired}
	status := c.status
	c.mu.Unlock()
	c.emit("github", status)
}

func (c *connection) now() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status
}
