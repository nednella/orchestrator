package codex

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/rpc"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/prompts"
	"github.com/nednella/orchestrator/internal/thread"
)

// oldest is the first codex whose protocol this package was written for.
var oldest = [3]int{0, 180, 0}

// anyEffort is a level that every model takes, for one whose own is not known.
const anyEffort = "medium"

const (
	approvalPolicy = "on-request"
	// approvalsReviewer keeps codex from having a model of OpenAI's answer its approvals.
	approvalsReviewer = "user"
)

var (
	errSignedOut error = &agent.NotReady{Reason: "Codex is not signed in: run `codex login` in a terminal"}
	errAPIKey    error = &agent.NotReady{Reason: "Codex is signed in with an API key, which pays for each message: run `codex login` in a terminal to sign in with ChatGPT"}
	errGone            = errors.New("Codex no longer has this thread's conversation: start a new thread")
	errInUse           = errors.New("Another codex has this thread's conversation open: close it there, then send your message again")
)

// clientInfo names orchestrator to OpenAI. It is the same for every version and every thread.
var clientInfo = map[string]string{"name": "orchestrator", "title": "Orchestrator", "version": "1"}

// initialize begins the handshake: codex's version, then its sign-in and the thread.
func (c *connection) initialize() {
	c.rpc.After(c.limits.handshake, func() {
		if !c.ready {
			c.fail(errors.New("Codex did not start its session in time"))
		}
	})
	greet(c.rpc, c.call, func(err error) {
		if err != nil {
			c.fail(err)
			return
		}
		c.open()
	})
}

// caller sends codex a request: rpc.Conn's Call, or connection.call, which hides the thread's token in the answer.
type caller func(method string, params any, done func(json.RawMessage, error))

// greet begins a run of codex, and fails when its version is too old.
func greet(codex *rpc.Conn, call caller, done func(error)) {
	call("initialize", map[string]any{
		"clientInfo": clientInfo,
		// Only thread/backgroundTerminals/list and /terminate need it.
		"capabilities": map[string]bool{"experimentalApi": true},
	}, func(r json.RawMessage, err error) {
		if v := versionOf(r); err == nil && agent.Older(v, oldest) {
			err = &agent.NotReady{Reason: fmt.Sprintf("Codex %s is too old for orchestrator: run `codex update` in a terminal", v)}
		}
		if err == nil {
			codex.Notify("initialized", nil)
		}
		done(err)
	})
}

// versionOf is the version in codex's answer to initialize, whose user agent begins with orchestrator/<version>.
func versionOf(answer json.RawMessage) string {
	var codex struct {
		UserAgent string `json:"userAgent"`
	}
	_ = json.Unmarshal(answer, &codex)
	_, rest, _ := strings.Cut(codex.UserAgent, "/")
	version, _, _ := strings.Cut(rest, " ")
	return version
}

// open asks for the account and the thread at once: codex opens a thread also when it is signed out, and asks OpenAI
// for the account, which takes a second.
func (c *connection) open() {
	var signIn, opened error
	left := 2
	done := func() {
		if left--; left > 0 {
			return
		}
		if err := cmp.Or(signIn, opened); err != nil {
			c.fail(err)
			return
		}
		c.begin()
	}
	askAccount(c.call, func(err error) {
		signIn = err
		done()
	})
	c.pickEffort(func() {
		c.openThread(func(err error) {
			opened = err
			done()
		})
	})
}

// pickEffort finds the level of a thread for which nothing picks one: the model's own. Codex's config may name one that
// the model refuses, so each turn names its level.
func (c *connection) pickEffort(done func()) {
	if c.effort != "" {
		done()
		return
	}
	listModels(c.call, func(models []agent.Model, err error) {
		if err != nil {
			c.logf("codex did not list its models: %v", err)
		}
		c.effort = cmp.Or(defaultEffort(models, c.start.Launch.Model), anyEffort)
		done()
	})
}

// askAccount gives why codex cannot run with its account, nil when it can or does not say.
func askAccount(call caller, done func(error)) {
	call("account/read", map[string]bool{"refreshToken": false}, func(r json.RawMessage, err error) {
		if err != nil {
			done(nil)
			return
		}
		done(signedIn(r))
	})
}

// signedIn is why codex cannot run with the account of its answer, nil when it can.
func signedIn(answer json.RawMessage) error {
	var a struct {
		Account *struct {
			Type string `json:"type"`
		} `json:"account"`
		Needed bool `json:"requiresOpenaiAuth"`
	}
	_ = json.Unmarshal(answer, &a)
	switch {
	case a.Account == nil && a.Needed:
		return errSignedOut
	case a.Account != nil && a.Account.Type == "apiKey":
		return errAPIKey
	}
	return nil
}

// threadParams are what thread/start, thread/resume and thread/fork take.
type threadParams struct {
	Thread       string `json:"threadId,omitempty"`
	LastTurn     string `json:"lastTurnId,omitempty"`
	ExcludeTurns bool   `json:"excludeTurns,omitempty"`
	Dir          string `json:"cwd"`
	Model        string `json:"model,omitempty"`
	Policy       string `json:"approvalPolicy"`
	Reviewer     string `json:"approvalsReviewer"`
	// Sandbox is always read-only: codex marks a repository as trusted in the owner's config when a thread starts there
	// that may write, and the repository's own MCP servers then start with no ask. Each turn says its own sandbox.
	Sandbox string         `json:"sandbox"`
	Config  map[string]any `json:"config"`
	Prompt  string         `json:"developerInstructions,omitempty"`
}

func (c *connection) openThread(done func(error)) {
	launch := c.start.Launch
	params := threadParams{
		Dir: c.start.Dir, Model: strings.TrimPrefix(launch.Model, modelPrefix),
		Policy: approvalPolicy, Reviewer: approvalsReviewer, Sandbox: "read-only",
		Config: c.config(),
		Prompt: launch.Prompt,
	}
	var sandbox []string
	if c.access != thread.Full {
		sandbox = []string{prompts.CodexSandbox()}
	}
	params.Prompt = strings.TrimPrefix(strings.Join(append([]string{params.Prompt, prompts.CodexQuestions()}, sandbox...), "\n\n"), "\n\n")
	method := "thread/start"
	if launch.Resume != "" {
		// The conversation keeps the prompt it began with, which may be one of a Full thread or of the thread it forks. Only
		// its new subagents get this one.
		method = "thread/resume"
		params.Thread, params.ExcludeTurns = launch.Resume, true
		c.notes = sandbox
		if launch.ForkNote != "" {
			c.notes = append(c.notes, launch.ForkNote)
		}
		c.untold = c.notes
	}
	if launch.ForkAt != "" {
		method = "thread/fork"
		if params.LastTurn = turnOf(launch.ForkAt); params.LastTurn == "" {
			done(errNotHeld)
			return
		}
	}
	c.call(method, params, func(r json.RawMessage, err error) {
		if err != nil {
			done(reason(err))
			return
		}
		var reply struct {
			Thread struct {
				ID string `json:"id"`
			} `json:"thread"`
			Model string `json:"model"`
		}
		if err := json.Unmarshal(r, &reply); err != nil {
			done(fmt.Errorf("Codex's thread: %w", err))
			return
		}
		c.thread, c.model = reply.Thread.ID, reply.Model
		done(nil)
	})
}

// begin ends the handshake: the thread takes messages.
func (c *connection) begin() {
	if c.failure != nil || c.rpc.Ended() {
		return
	}
	c.ready, c.saved = true, c.start.Launch.Resume != ""
	c.counted = c.counted || !c.saved
	c.answered.Store(true)
	c.tellSession()
	c.host.Event(chat.Event{Kind: chat.KindMode, Text: chat.ModeOf(c.access)})
	for _, f := range c.onReady {
		f()
	}
	c.flush()
}

// tellSession tells the host of the session. It names the conversation only once codex has it on disk, which is at its
// first message: no later run could resume it before.
func (c *connection) tellSession() {
	id := ""
	if c.saved {
		id = c.thread
	}
	c.host.Event(chat.Event{Kind: chat.KindInit, ID: id, Cwd: c.start.Dir, Origin: c.start.Dir, Model: modelPrefix + c.model, Effort: c.effort})
}
