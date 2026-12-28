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

// errGone replaces agy's own words, which tell of calls that the owner cannot make.
var errGone = errors.New("Antigravity no longer has this thread's conversation: start a new thread")

// openSession starts the launch's conversation, or goes on with it. A conversation keeps its system prompt, and one
// given again piles up on it.
func (c *connection) openSession() {
	launch := c.start.Launch
	params := map[string]any{"cwd": c.start.Dir, "mcpServers": c.servers}
	var meta antigravityMeta
	if c.server != "" {
		meta.EagerMCPServers = []string{c.server}
	}
	method := "session/new"
	if launch.Resume != "" {
		method = "session/resume"
		params["sessionId"] = launch.Resume
	} else if prompt := strings.TrimSpace(launch.Prompt + "\n\n" + projectRules(c.start.Dir)); prompt != "" {
		meta.SystemPrompt = &systemPrompt{prompt}
	}
	params["_meta"] = map[string]any{"antigravity": meta}
	c.call(method, params, func(r result, err error) {
		if err != nil && strings.HasPrefix(err.Error(), "Failed to read session ") {
			err = errGone
		}
		if err != nil {
			c.fail(err)
			return
		}
		var session struct {
			ID string `json:"sessionId"`
		}
		if err := json.Unmarshal(r, &session); err != nil {
			c.fail(fmt.Errorf("Antigravity's session: %w", err))
			return
		}
		c.session = cmp.Or(launch.Resume, session.ID)
		c.readOptions(r)
		// The effort comes after the model, which may not take the one before. Neither they nor the mode outlive agy's
		// process.
		options := []option{}
		if model := strings.TrimPrefix(launch.Model, modelPrefix); model != "" {
			options = append(options, option{modelOption, model})
		}
		if launch.Effort != "" {
			options = append(options, option{effortOption, launch.Effort})
		}
		c.setOptions(options, func(err error) {
			if err != nil {
				c.fail(err)
				return
			}
			c.setMode(c.access, func(err error) {
				if err != nil {
					c.fail(err)
					return
				}
				c.begin()
			})
		})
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
func (c *connection) readOptions(r result) {
	var reply struct {
		Options []struct {
			ID    string          `json:"id"`
			Value json.RawMessage `json:"currentValue"`
		} `json:"configOptions"`
	}
	if json.Unmarshal(r, &reply) != nil || reply.Options == nil {
		return
	}
	c.effort = ""
	for _, o := range reply.Options {
		switch o.ID {
		case modelOption:
			_ = json.Unmarshal(o.Value, &c.model)
		case effortOption:
			_ = json.Unmarshal(o.Value, &c.effort)
		}
	}
}

// setOptions sets the options one after another, up to the first agy refuses.
func (c *connection) setOptions(options []option, done func(error)) {
	if len(options) == 0 {
		done(nil)
		return
	}
	c.call("session/set_config_option", map[string]any{"sessionId": c.session, "configId": options[0].id, "value": options[0].value}, func(r result, err error) {
		if err != nil {
			done(err)
			return
		}
		c.readOptions(r)
		c.setOptions(options[1:], done)
	})
}

// setMode sets agy's mode for the access. Full is agy's default mode too: the connection answers its asks, so an access
// changes with no restart.
func (c *connection) setMode(a thread.Access, done func(error)) {
	mode := "default"
	if a == thread.Read {
		mode = "plan"
	}
	c.call("session/set_mode", map[string]any{"sessionId": c.session, "modeId": mode}, func(_ result, err error) { done(err) })
}

// begin ends the handshake: the session takes messages.
func (c *connection) begin() {
	if c.failure != nil {
		return
	}
	c.ready = true
	c.answered.Store(true)
	c.host.Event(chat.Event{Kind: chat.KindInit, ID: c.session, Cwd: c.start.Dir, Origin: c.start.Dir, Model: modelPrefix + c.model, Effort: c.effort})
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
