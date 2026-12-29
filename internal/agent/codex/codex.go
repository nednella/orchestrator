// Package codex is Codex, OpenAI's CLI, as orchestrator runs it: over the protocol that `codex app-server` speaks on its
// stdin and stdout.
package codex

import (
	"cmp"
	"context"
	"errors"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/rpc"
	"github.com/nednella/orchestrator/internal/thread"
	"github.com/nednella/orchestrator/internal/usage"
)

const (
	name  = "codex"
	label = "Codex"
	// modelPrefix starts the id outside this package of each of codex's models, as codex/gpt-6-luna.
	modelPrefix = name + "/"
)

// effortSetting is the key of the effort in the settings that Connection.SetOptions takes.
const effortSetting = "effort"

// Provider runs Codex. The durations are for tests to shorten: zero is the default of each.
type Provider struct {
	// environ is the environment codex is found and run in to list its models, which catalog keeps.
	environ []string
	catalog *agent.Catalog
	// handshake is how long codex may take until its thread is open.
	handshake time.Duration
	// stopLimit is how long codex has to end a turn after an interrupt, and then to end the turn's commands.
	stopLimit time.Duration
	// editLimit is how long codex may take to go back to before a message.
	editLimit time.Duration
	// nameLimit is how long what codex tells of a thread waits for the item that names it as a subagent's.
	nameLimit time.Duration
}

// New is the agent whose command is found in env.
func New(env []string) Provider {
	p := Provider{environ: env}
	p.catalog = agent.NewCatalog(p.listModels)
	return p
}

func (p Provider) Name() string { return name }

func (p Provider) Label() string { return label }

// Capabilities: codex tells of the end of a background command or a subagent in no turn of its own.
func (p Provider) Capabilities() agent.Capabilities {
	return agent.Capabilities{
		RewindConversation: true, Fork: true, WholeTurns: true, TurnsHoldJoined: true,
		LaunchFile: true, SessionFirst: true, KeepsPrompt: true, ReadsUnasked: true, FullNeedsRestart: true,
	}
}

// OrchestratorTool trusts the prefix: the connection gives it to the tools of its own server alone.
func (p Provider) OrchestratorTool(tool string) string {
	name, ok := strings.CutPrefix(tool, orchestratorPrefix)
	if !ok {
		return ""
	}
	return name
}

// Command takes nothing of the launch: the connection gives codex all of it on stdin.
func (p Provider) Command(agent.Launch) []string { return []string{name, "app-server"} }

func (p Provider) Env(agent.Launch) []string { return nil }

func (p Provider) AskTool() string { return "request_user_input" }

// Fill picks the level that the model runs at by itself. Codex's config has no say, as in a turn.
func (p Provider) Fill(_ string, l agent.Launch) agent.Launch {
	l.Effort = cmp.Or(l.Effort, defaultEffort(p.catalog.Known(), l.Model))
	return l
}

var errNoFileRewind = &agent.Unsupported{Reason: "Codex cannot rewind files"}

func (p Provider) FastSettings(bool) map[string]any { return nil }

func (p Provider) EffortSettings(effort string) map[string]any {
	return map[string]any{effortSetting: effort}
}

func (p Provider) Prepare(agent.Launch) error { return nil }

// Transcript is "": the format of codex's own files changes with its version.
func (p Provider) Transcript(string, string) string { return "" }

func (p Provider) TranscriptEffort(effort string) string { return effort }

func (p Provider) Usage(usage.Mark) usage.Reader { return nil }

var errNotInstalled = errors.New("Codex is not installed: install it or put `codex` on PATH")

// Connect starts codex. Its thread is opened while Wait runs, and a message sent before it is open waits for it.
func (p Provider) Connect(ctx context.Context, s agent.Start, h agent.Host) (agent.Connection, error) {
	var server agent.MCPServer
	if path := s.Launch.MCPConfig; path != "" {
		var err error
		if server, err = agent.ReadMCPServer(path); err != nil {
			return nil, err
		}
		s.Secret = server.Token()
	}
	run, stop := context.WithCancel(ctx)
	process, err := agent.StartProcess(run, s)
	if err != nil {
		stop()
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errNotInstalled
		}
		return nil, err
	}
	p.handshake = cmp.Or(p.handshake, 90*time.Second)
	p.stopLimit = cmp.Or(p.stopLimit, 20*time.Second)
	// Codex itself gives the thread it closes for a revert 20 seconds.
	p.editLimit = cmp.Or(p.editLimit, time.Minute)
	p.nameLimit = cmp.Or(p.nameLimit, 10*time.Second)
	c := &connection{
		ctx: ctx, start: s, host: h, process: process, stop: stop, limits: p, server: server,
		answered: new(atomic.Bool), access: thread.StoredAccess(string(s.Launch.Access)),
		effort: s.Launch.Effort, totals: map[string]breakdown{}, openedWith: map[string][]*message{},
		strangers: map[string][]rpc.Request{},
	}
	if s.PlanOnly {
		c.access = thread.Read
	}
	c.rpc = rpc.New(name, process.Stdin, c.receive, c.logf)
	return c, nil
}

var (
	_ agent.Provider     = Provider{}
	_ agent.LimitsTeller = Provider{}
	_ agent.Connection   = (*connection)(nil)
)
