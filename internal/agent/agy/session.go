package agy

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/mcp"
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
	} else if launch.Prompt != "" {
		meta.SystemPrompt = &systemPrompt{launch.Prompt}
	}
	params["_meta"] = map[string]any{"antigravity": meta}
	c.call(method, params, func(r result, err error) {
		if err != nil {
			c.fail(err)
			return
		}
		var session struct {
			ID      string `json:"sessionId"`
			Options []struct {
				ID    string          `json:"id"`
				Value json.RawMessage `json:"currentValue"`
			} `json:"configOptions"`
		}
		if err := json.Unmarshal(r, &session); err != nil {
			c.fail(fmt.Errorf("Antigravity's session: %w", err))
			return
		}
		c.session = cmp.Or(launch.Resume, session.ID)
		model := strings.TrimPrefix(launch.Model, modelPrefix)
		for _, o := range session.Options {
			if o.ID == modelOption && model == "" {
				_ = json.Unmarshal(o.Value, &c.model)
			}
		}
		c.model = cmp.Or(model, c.model)
		// The effort comes after the model, which sets one of its own. Neither they nor the mode outlive agy's process.
		options := []option{}
		if model != "" {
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

type option struct {
	id    string
	value any
}

// setOptions sets the options one after another, up to the first agy refuses.
func (c *connection) setOptions(options []option, done func(error)) {
	if len(options) == 0 {
		done(nil)
		return
	}
	c.call("session/set_config_option", map[string]any{"sessionId": c.session, "configId": options[0].id, "value": options[0].value}, func(_ result, err error) {
		if err != nil {
			done(err)
			return
		}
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
	c.host.Event(chat.Event{Kind: chat.KindInit, ID: c.session, Cwd: c.start.Dir, Origin: c.start.Dir, Model: modelPrefix + c.model})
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
