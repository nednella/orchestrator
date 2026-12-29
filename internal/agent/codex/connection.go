package codex

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/rpc"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/thread"
)

// saidMost is how much of a line of codex's stderr an error quotes, in characters.
const saidMost = 300

// connection is one run of `codex app-server`, with one thread of codex's. The goroutine that runs Wait does all its
// work, which reaches it through rpc, so it alone uses the fields below rpc and calls the Host.
type connection struct {
	// ctx is the host's, and stop ends codex alone.
	ctx     context.Context
	stop    context.CancelFunc
	start   agent.Start
	host    agent.Host
	process *agent.Process
	limits  Provider
	// server is the one of the orchestrator tools, with no name when the thread has none.
	server agent.MCPServer

	answered *atomic.Bool

	rpc *rpc.Conn

	// failure is why orchestrator ended codex: its thread did not open, a turn did not stop, or an edit did not end.
	failure error
	// ready is set once the thread is open, which onReady waits for.
	ready   bool
	onReady []func()
	access  thread.Access
	// notes are the texts that the prompt of the conversation may lack, and untold the ones that go before the next
	// message, since this run has not told the model of them.
	notes, untold []string
	// thread is codex's id of the conversation, and model the one it runs on. effort goes with each turn, "" until the
	// handshake has picked one.
	thread, model, effort string
	// saved is set once codex has the thread on disk.
	saved bool

	// turn is the open turn, nil while none is.
	turn *turn
	// asks wait on the owner.
	asks agent.Asks[*ask]
	// waiting are the messages that codex has not taken in: the reasons of denials, then the host's, each oldest first.
	waiting []*message
	// openedWith are the reasons that went to codex with a message of the host's, by the id of that.
	openedWith map[string][]*message
	// sending is set while codex has not answered whether it has a message, so that messages stay in order.
	sending bool
	// latest is the id of the latest turn of this run.
	latest string

	// texts are the replies and the thinking that codex still writes.
	texts []*text
	// calls are the tool calls whose end codex has not told.
	calls []*call
	// plans counts the plans the chat has shown.
	plans int
	// subagents are the ones that an item has named in this run, and strangers what codex told and asked of each thread
	// that none has named yet.
	subagents []*subagent
	strangers map[string][]rpc.Request

	// tally is that of the thread's own agent, and totals what it was at the end of each turn.
	tally
	totals map[string]breakdown

	// reverting finds out what became of the revert that codex has not confirmed, nil for none.
	reverting func()
}

func (c *connection) logf(format string, args ...any) {
	fmt.Fprintln(c.start.Echo, "host: "+c.start.Hide(fmt.Sprintf(format, args...)))
}

func (c *connection) Wait() error {
	c.initialize()
	c.rpc.Run(c.process.Stdout)
	byItself := c.failure == nil && c.ctx.Err() == nil
	if c.ready {
		c.leave(byItself)
		if c.reverting != nil {
			c.reverting()
		}
		c.host.Ended()
	}
	c.rpc.End()
	if !c.ready {
		for _, f := range c.onReady {
			f()
		}
	}
	err := c.process.Wait()
	c.stop()
	switch {
	case c.failure != nil:
		return c.failure
	case !byItself:
		return err
	case !c.ready:
		return endedBefore("its session started", c.process.Stderr())
	case err != nil:
		return fmt.Errorf("Codex ended by itself: %w", err)
	}
	return nil
}

// leave closes what codex left open when it ended: its turn, unless the host ended the run, and the messages it never took
// in.
func (c *connection) leave(byItself bool) {
	for _, a := range c.subagents {
		c.closeTexts(a)
		c.endCount(&a.tally, nil)
	}
	c.closeTexts(nil)
	if c.turn != nil {
		c.endCount(&c.tally, c.turn.failure)
	}
	if c.ctx.Err() == nil {
		for _, call := range slices.Clone(c.calls) {
			if !call.background {
				c.finish(call, "Codex ended before this did", true)
			}
		}
	}
	if c.turn != nil && c.ctx.Err() == nil {
		// Wait returns why orchestrator ended codex, which the chat shows after the turn.
		why := ""
		if byItself {
			why = "Codex ended before the turn did"
			if !c.turn.accepted && !c.turn.carriesOn || c.waits(c.turn.awaited) {
				why = "Codex ended before it took the message: send it again"
			}
		}
		c.host.Event(chat.Event{Kind: chat.KindTurnEnd, Error: true, Text: why})
	}
	var ids []string
	for _, m := range c.waiting {
		ids = append(ids, m.id)
	}
	c.waiting = nil
	c.host.Dropped(ids)
}

// endedBefore is the error of a codex that ended by itself before what it was started for. It gives the error codex wrote
// on stderr, which may come after warnings, or else its first line.
func endedBefore(what, stderr string) error {
	said := ""
	for line := range strings.Lines(stderr) {
		line = strings.TrimSpace(line)
		if reason, ok := strings.CutPrefix(line, "Error: "); ok {
			said = reason
			break
		}
		said = cmp.Or(said, line)
	}
	return errors.New(strings.TrimSuffix("Codex ended before "+what+": "+cut(said, saidMost), ": "))
}

// fail ends codex for the reason err. One that has ended by itself fails every request that waits, which is no reason.
func (c *connection) fail(err error) {
	if c.failure == nil && !c.rpc.Ended() {
		c.failure = err
	}
	c.stop()
}

// whenReady runs f once the thread is open, or codex has ended.
func (c *connection) whenReady(f func()) {
	if c.ready || c.rpc.Ended() {
		f()
		return
	}
	c.onReady = append(c.onReady, f)
}

func (c *connection) Answered() bool { return c.answered.Load() }

func (c *connection) Err() error { return c.rpc.Err() }

// hidden is what codex wrote without the thread's token, which JSON holds as it is.
func (c *connection) hidden(written json.RawMessage) json.RawMessage {
	return json.RawMessage(c.start.Hide(string(written)))
}

// call sends a request. done gets codex's answer or its refusal without the thread's token, or an error when codex ends
// without one.
func (c *connection) call(method string, params any, done func(json.RawMessage, error)) {
	c.rpc.Call(method, params, func(r json.RawMessage, err error) {
		var refused *rpc.Error
		if errors.As(err, &refused) {
			refused.Message = c.start.Hide(refused.Message)
		}
		done(c.hidden(r), err)
	})
}

// receive sorts what codex tells and asks by its thread: each subagent has one of its own.
func (c *connection) receive(r rpc.Request) {
	var of struct {
		Thread string `json:"threadId"`
	}
	_ = json.Unmarshal(r.Params, &of)
	by := c.subagentOf(of.Thread)
	if by == nil && of.Thread != "" && of.Thread != c.thread {
		c.hold(of.Thread, r)
		return
	}
	c.handle(r, by)
}

// handle follows what the agent by does.
func (c *connection) handle(r rpc.Request, by *subagent) {
	if r.ID != nil {
		c.asked(r, by)
		return
	}
	r.Params = c.hidden(r.Params)
	switch r.Method {
	case "turn/started":
		if by != nil {
			c.subagentStarted(by, r.Params)
			return
		}
		c.turnStarted(r.Params)
	case "turn/completed":
		if by != nil {
			c.subagentCompleted(by, r.Params)
			return
		}
		c.turnCompleted(r.Params)
	case "thread/status/changed":
		c.statusChanged(by, r.Params)
	case "turn/plan/updated":
		c.planned(by, r.Params)
	case "item/started":
		c.itemStarted(by, r.Params)
	case "item/completed":
		c.itemCompleted(by, r.Params)
	case "item/agentMessage/delta":
		c.wrote(by, chat.KindMessage, r.Params)
	case "item/reasoning/summaryTextDelta":
		c.wrote(by, chat.KindThought, r.Params)
	case "serverRequest/resolved":
		c.resolved(r.Params)
	case "thread/tokenUsage/updated":
		c.used(by, r.Params)
	case "account/rateLimits/updated":
		c.limited(r.Params)
	case "error":
		c.failed(r.Params)
	}
}

// SetAccess needs no answer of codex's, whose sandbox is the same for Read and Supervised. A change to or from Full is a
// restart: what codex started with no sandbox, a turn of its own or a command, would go on with none.
func (c *connection) SetAccess(access thread.Access, done func(error)) error {
	return c.rpc.Do(func() {
		if access != c.access && (access == thread.Full || c.access == thread.Full) {
			done(errors.New("Codex changes to or from Full access only when it starts"))
			return
		}
		c.access = access
		done(nil)
	})
}

// SetOptions needs no answer of codex's: the next turn starts with the settings.
func (c *connection) SetOptions(_ context.Context, settings map[string]any) error {
	effort := ""
	for key, value := range settings {
		level, ok := value.(string)
		if key != effortSetting || !ok || level == "" {
			return fmt.Errorf("Codex has no setting %q with the value %v", key, value)
		}
		effort = level
	}
	if effort == "" {
		return nil
	}
	return c.rpc.Do(func() { c.effort = effort })
}

func (c *connection) RewindFiles(context.Context, string, bool) (agent.FileChanges, error) {
	return agent.FileChanges{}, errNoFileRewind
}

// waits reports whether codex has not taken in the message id.
func (c *connection) waits(id string) bool {
	return slices.ContainsFunc(c.waiting, func(m *message) bool { return m.id == id })
}

// take removes the message id from the ones that wait, nil when it is not among them.
func (c *connection) take(id string) *message {
	i := slices.IndexFunc(c.waiting, func(m *message) bool { return m.id == id })
	if i < 0 {
		return nil
	}
	m := c.waiting[i]
	c.waiting = slices.Delete(c.waiting, i, i+1)
	return m
}
