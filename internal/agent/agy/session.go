package agy

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/mcp"
	"github.com/nednella/orchestrator/internal/prompts"
	"github.com/nednella/orchestrator/internal/thread"
)

// oldest is the first agy whose sessions take the MCP servers whose tools the model sees by name.
var oldest = [3]int{1, 5, 26}

// The ids of the session's options.
const (
	modelOption  = "model"
	effortOption = "thought_level"
)

type mcpServer struct {
	Name    string   `json:"name"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Env     []envVar `json:"env"`
}

type envVar struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// readServers reads the MCP config at path, "" for none, as the servers of a session. own is the name agy gets for the
// orchestrator server. agy names a tool mcp_<server>_<tool> and renames a server whose name the owner's or the
// repository's own config has too, so the server gets a name that no config holds: the tools under it are ours alone.
// The path is the thread's, so the name stays when the thread wakes.
func readServers(path string) (servers []mcpServer, own string, err error) {
	servers = []mcpServer{}
	if path == "" {
		return servers, "", nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", fmt.Errorf("reading the MCP config: %w", err)
	}
	var config struct {
		Servers map[string]struct {
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, "", fmt.Errorf("reading the MCP config: %w", err)
	}
	s, ok := config.Servers[mcp.Server]
	if !ok {
		return nil, "", fmt.Errorf("the MCP config %s has no server %s", path, mcp.Server)
	}
	own = fmt.Sprintf("%s-%.4x", mcp.Server, sha256.Sum256([]byte(path)))
	env := []envVar{}
	for _, key := range slices.Sorted(maps.Keys(s.Env)) {
		env = append(env, envVar{key, s.Env[key]})
	}
	return append(servers, mcpServer{own, s.Command, append([]string{}, s.Args...), env}), own, nil
}

// sessionParams are what each request that opens a session takes. ID is the conversation to go on with or to fork.
type sessionParams struct {
	Dir     string      `json:"cwd"`
	Servers []mcpServer `json:"mcpServers"`
	ID      string      `json:"sessionId,omitempty"`
	Meta    sessionMeta `json:"_meta"`
}

type sessionMeta struct {
	Antigravity antigravityMeta `json:"antigravity"`
	JetBrains   *jetBrainsMeta  `json:"jetbrains,omitempty"`
}

type antigravityMeta struct {
	SystemPrompt    *systemPrompt `json:"systemPrompt,omitempty"`
	EagerMCPServers []string      `json:"eagerMcpServers,omitempty"`
}

type systemPrompt struct {
	Append string `json:"append"`
}

// initialize begins the handshake: agy's version, then its session, then the session's options.
func (c *connection) initialize() {
	time.AfterFunc(c.limits.handshake, func() {
		c.work.push(func() {
			if !c.ready {
				c.fail(errors.New("Antigravity did not start its session in time"))
			}
		})
	})
	c.call("initialize", map[string]any{
		"protocolVersion": 1,
		"clientInfo":      map[string]string{"name": mcp.Server, "version": "1"},
		"clientCapabilities": map[string]any{
			"fs":          map[string]bool{"readTextFile": false, "writeTextFile": false},
			"terminal":    false,
			"elicitation": map[string]any{"form": struct{}{}},
		},
	}, func(r result, err error) {
		if err != nil {
			c.fail(err)
			return
		}
		var agy struct {
			Info struct {
				Version string `json:"version"`
			} `json:"agentInfo"`
		}
		_ = json.Unmarshal(r, &agy)
		if older(agy.Info.Version, oldest) {
			c.fail(fmt.Errorf("Antigravity %s is too old for orchestrator: run `agy update` in a terminal", agy.Info.Version))
			return
		}
		c.openSession()
	})
}

// older reports whether version, as 1.5.26, comes before v. A version it cannot read does not.
func older(version string, v [3]int) bool {
	parts := strings.SplitN(version, ".", 3)
	if len(parts) != 3 {
		return false
	}
	parts[2], _, _ = strings.Cut(parts[2], "-")
	var got [3]int
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil {
			return false
		}
		got[i] = n
	}
	return slices.Compare(got[:], v[:]) < 0
}

// session is a conversation that agy has open, with the model and the effort it is at.
type session struct{ id, model, effort string }

// openSession starts the launch's conversation, goes on with it or forks it.
func (c *connection) openSession() {
	launch := c.start.Launch
	opened := func(s session, err error) {
		if err != nil {
			c.fail(err)
			return
		}
		c.session = s
		c.configure(&c.session, strings.TrimPrefix(launch.Model, modelPrefix), launch.Effort, func(err error) {
			if err != nil {
				c.fail(err)
				return
			}
			c.begin()
		})
	}
	switch {
	case launch.ForkAt != "":
		c.fork(launch.Resume, launch.ForkAt, opened)
	case launch.Resume != "":
		c.open("session/resume", c.params(launch.Resume, launch.ForkNote), opened)
	default:
		c.newSession(opened)
	}
}

// newSession starts an empty conversation.
func (c *connection) newSession(done func(session, error)) {
	c.open("session/new", c.params("", strings.TrimSpace(c.start.Launch.Prompt+"\n\n"+projectRules(c.start.Dir))), done)
}

// params are those of a session of the conversation id, "" for a new one. A conversation keeps the prompt it began with
// for good, but one given later only as long as agy's process lives.
func (c *connection) params(id, prompt string) sessionParams {
	p := sessionParams{Dir: c.start.Dir, Servers: c.servers, ID: id}
	if c.server != "" {
		p.Meta.Antigravity.EagerMCPServers = []string{c.server}
	}
	if prompt != "" {
		p.Meta.Antigravity.SystemPrompt = &systemPrompt{prompt}
	}
	return p
}

// errGone replaces agy's own words, which tell of calls that the owner cannot make.
var errGone = errors.New("Antigravity no longer has this thread's conversation: start a new thread")

// open asks for a session with method. When agy names none, it is the one of params.
func (c *connection) open(method string, params sessionParams, done func(session, error)) {
	c.call(method, params, func(r result, err error) {
		if err != nil && strings.HasPrefix(err.Error(), "Failed to read session ") {
			err = errGone
		}
		if err != nil {
			done(session{}, err)
			return
		}
		var reply struct {
			ID string `json:"sessionId"`
		}
		if err := json.Unmarshal(r, &reply); err != nil {
			done(session{}, fmt.Errorf("Antigravity's session: %w", err))
			return
		}
		s := session{id: cmp.Or(reply.ID, params.ID)}
		s.readOptions(r)
		done(s, nil)
	})
}

// configure gives the session the model, "" for agy's own, the effort, "" for the model's, and the thread's mode. None
// of them outlives agy's process or goes over to a fork. The effort comes after the model, which may not take the one
// before.
func (c *connection) configure(s *session, model, effort string, done func(error)) {
	options := []option{}
	if model != "" {
		options = append(options, option{modelOption, model})
	}
	if effort != "" {
		options = append(options, option{effortOption, effort})
	}
	c.setOptions(s, options, func(err error) {
		if err != nil {
			done(err)
			return
		}
		c.setMode(s.id, c.access, done)
	})
}

const (
	// claudeRules is the rules file of a project that agy does not read.
	claudeRules = "CLAUDE.md"
	// maxRules is how much of it goes into the system prompt.
	maxRules = 64 << 10
)

// projectRules is the text of the CLAUDE.md in dir, for a project that has no rules file agy reads itself. A repository
// can make the file a link to one outside dir, which the root refuses: the text goes to Google with no ask.
func projectRules(dir string) string {
	for _, own := range []string{"AGENTS.md", "GEMINI.md"} {
		if _, err := os.Stat(filepath.Join(dir, own)); err == nil {
			return ""
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return ""
	}
	defer root.Close()
	file, err := root.OpenFile(claudeRules, os.O_RDONLY|syscall.O_NONBLOCK, 0) // the open of a pipe would wait
	if err != nil {
		return ""
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	rules, err := io.ReadAll(io.LimitReader(file, maxRules+1))
	if err != nil || len(bytes.TrimSpace(rules)) == 0 {
		return ""
	}
	if len(rules) > maxRules {
		return prompts.CutProjectRules(claudeRules, strings.ToValidUTF8(string(rules[:maxRules]), ""))
	}
	return prompts.ProjectRules(claudeRules, string(rules))
}

type option struct {
	id    string
	value any
}

// readOptions keeps the model and the effort of a reply that lists the session's options. A model with no levels has no
// option for them.
func (s *session) readOptions(r result) {
	var reply struct {
		Options []struct {
			ID    string          `json:"id"`
			Value json.RawMessage `json:"currentValue"`
		} `json:"configOptions"`
	}
	if json.Unmarshal(r, &reply) != nil || reply.Options == nil {
		return
	}
	s.effort = ""
	for _, o := range reply.Options {
		switch o.ID {
		case modelOption:
			_ = json.Unmarshal(o.Value, &s.model)
		case effortOption:
			_ = json.Unmarshal(o.Value, &s.effort)
		}
	}
}

// setOptions sets the session's options one after another, up to the first agy refuses.
func (c *connection) setOptions(s *session, options []option, done func(error)) {
	if len(options) == 0 {
		done(nil)
		return
	}
	c.call("session/set_config_option", map[string]any{"sessionId": s.id, "configId": options[0].id, "value": options[0].value}, func(r result, err error) {
		if err != nil {
			done(err)
			return
		}
		s.readOptions(r)
		c.setOptions(s, options[1:], done)
	})
}

// setMode sets the mode of the session with the id for the access. Full is agy's default mode too: the connection
// answers its asks, so an access changes with no restart.
func (c *connection) setMode(session string, a thread.Access, done func(error)) {
	mode := "default"
	if a == thread.Read {
		mode = "plan"
	}
	c.call("session/set_mode", map[string]any{"sessionId": session, "modeId": mode}, func(_ result, err error) { done(err) })
}

// begin ends the handshake: the session takes messages.
func (c *connection) begin() {
	if c.failure != nil {
		return
	}
	c.ready = true
	c.answered.Store(true)
	c.host.Event(chat.Event{Kind: chat.KindInit, ID: c.session.id, Cwd: c.start.Dir, Origin: c.start.Dir, Model: modelPrefix + c.session.model, Effort: c.session.effort})
	c.host.Event(chat.Event{Kind: chat.KindMode, Text: chat.ModeOf(c.access)})
	later := c.later
	c.later = nil
	for _, f := range later {
		f()
	}
	c.flush()
}

// fail ends a run whose session did not start, for the reason err.
func (c *connection) fail(err error) {
	if c.failure == nil {
		c.failure = err
	}
	c.stop()
}
