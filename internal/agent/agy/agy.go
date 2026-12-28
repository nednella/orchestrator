// Package agy is Antigravity, Google's CLI agy, as orchestrator runs it: over the Agent Client Protocol that `agy acp`
// speaks on its stdin and stdout.
package agy

import (
	"cmp"
	"context"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/mcp"
	"github.com/nednella/orchestrator/internal/thread"
	"github.com/nednella/orchestrator/internal/usage"
)

const (
	name  = "agy"
	label = "Antigravity"
	// modelPrefix starts the id outside this package of each of agy's models, as agy/gemini-4-neon.
	modelPrefix = name + "/"
)

// toolPrefix starts the name the connection gives each tool of the orchestrator server.
const toolPrefix = "mcp__" + mcp.Server + "__"

// toolLimit is how long agy lets a call of an MCP tool run. Nothing makes it longer.
const toolLimit = 3 * time.Minute

// Provider runs Antigravity. The durations are for tests to shorten: zero is the default of each.
type Provider struct {
	// environ is the environment agy is found and run in to list its models, which catalog keeps.
	environ []string
	catalog *catalog
	// handshake is how long agy may take until its session is ready.
	handshake time.Duration
	// quiet is how long a turn agy started by itself lasts after a reply of it ended, since agy does not say when such a
	// turn ends. In every recorded session a tool call of a reply came within a millisecond of the reply's end.
	quiet time.Duration
	// silence is how long such a turn lasts when agy writes nothing at all, as after a daemon it never tells of.
	silence time.Duration
	// promptSilence is how long agy may leave a prompt open and write nothing, with no tool running and no approval
	// waiting.
	promptSilence time.Duration
	// cancelGrace is how long agy has to end a turn after an interrupt.
	cancelGrace time.Duration
	// accessLimit is how long agy has to answer a change of access. It is well below the time the host waits, so the
	// connection is the one that says whether the change failed.
	accessLimit time.Duration
	// busyRetry is how long a prompt waits that agy refused because it has not taken an answer or a stop in yet.
	busyRetry time.Duration
}

// New is the agent whose command is found in env.
func New(env []string) Provider { return Provider{environ: env, catalog: &catalog{}} }

func (p Provider) Name() string { return name }

func (p Provider) Label() string { return label }

// Capabilities: agy can fork a conversation, but this connection does not yet. Full needs no restart, since the connection
// answers agy's asks itself.
func (p Provider) Capabilities() agent.Capabilities {
	return agent.Capabilities{LaunchFile: true, SessionFirst: true, KeepsPrompt: true, ToolLimit: toolLimit}
}

// OrchestratorTool trusts the prefix: the connection gives it to the tools of its own server alone.
func (p Provider) OrchestratorTool(tool string) string {
	name, ok := strings.CutPrefix(tool, toolPrefix)
	if !ok {
		return ""
	}
	return name
}

// Command takes nothing of the launch: agy acp has no flags for it, so the launch file carries it.
func (p Provider) Command(agent.Launch) []string { return []string{name, "acp"} }

func (p Provider) Env(agent.Launch) []string { return nil }

func (p Provider) AskTool() string { return questionTool }

// Fill leaves an empty effort to agy, which has one of its own for each model.
func (p Provider) Fill(_ string, l agent.Launch) agent.Launch { return l }

func (p Provider) FastSettings(bool) map[string]any { return nil }

func (p Provider) EffortSettings(effort string) map[string]any {
	return map[string]any{effortOption: effort}
}

func (p Provider) Prepare(agent.Launch) error { return nil }

// Transcript is "": agy keeps a conversation in a database of its own.
func (p Provider) Transcript(string, string) string { return "" }

func (p Provider) TranscriptEffort(effort string) string { return effort }

// Usage reads nothing, since there is no transcript to read.
func (p Provider) Usage(from usage.Mark) usage.Reader { return usage.NewCursor(from) }

// Connect starts agy. Its session is made while Wait runs, and a message sent before it is ready waits for it.
func (p Provider) Connect(ctx context.Context, s agent.Start, h agent.Host) (agent.Connection, error) {
	if s.Launch.ForkAt != "" {
		return nil, &agent.Unsupported{Reason: "Antigravity cannot fork a thread"}
	}
	servers, own, err := readServers(s.Launch.MCPConfig)
	if err != nil {
		return nil, err
	}
	run, stop := context.WithCancel(ctx)
	process, err := agent.StartProcess(run, s)
	if err != nil {
		stop()
		return nil, err
	}
	p.handshake = cmp.Or(p.handshake, 90*time.Second)
	p.quiet = cmp.Or(p.quiet, 2*time.Second)
	p.silence = cmp.Or(p.silence, time.Minute)
	p.promptSilence = cmp.Or(p.promptSilence, 15*time.Minute)
	p.cancelGrace = cmp.Or(p.cancelGrace, 10*time.Second)
	p.accessLimit = cmp.Or(p.accessLimit, 5*time.Second)
	p.busyRetry = cmp.Or(p.busyRetry, 100*time.Millisecond)
	c := &connection{
		ctx: ctx, start: s, host: h, process: process, stop: stop, limits: p,
		work: newQueue[func()](), out: newQueue[[]byte](), answered: new(atomic.Bool),
		replies: map[int64]func(result, error){}, servers: servers, server: own, home: homeOf(s.Env), access: thread.StoredAccess(string(s.Launch.Access)),
		finished: map[string]bool{}, children: map[string]string{},
	}
	if s.PlanOnly {
		c.access = thread.Read
	}
	c.work.push(c.initialize)
	go c.write(process.Stdin)
	return c, nil
}

// homeOf is the home folder of a process started with env.
func homeOf(env []string) string {
	for _, v := range slices.Backward(env) {
		if home, ok := strings.CutPrefix(v, "HOME="); ok {
			return home
		}
	}
	return os.Getenv("HOME")
}

var (
	_ agent.Provider   = Provider{}
	_ agent.Connection = (*connection)(nil)
)

// emit tells the host of e. What agy writes with no prompt open opens a turn in the host, which the connection must end.
func (c *connection) emit(e chat.Event) {
	if e.Agent == "" {
		switch e.Kind {
		case chat.KindDelta, chat.KindThinking, chat.KindThought, chat.KindMessage, chat.KindToolUse:
			c.openOwnTurn()
		}
	}
	c.host.Event(e)
}
