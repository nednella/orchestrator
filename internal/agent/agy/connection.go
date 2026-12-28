package agy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/thread"
)

// connection is one run of `agy acp`. The goroutine that runs Wait does all its work: what agy writes, what an operation
// asks and what a timer brings reach it through the work queue, so it alone uses the fields below work and calls the
// Host. It never waits on agy, whose input a goroutine of its own writes.
type connection struct {
	// ctx is the host's, and stop ends agy alone.
	ctx     context.Context
	stop    context.CancelFunc
	start   agent.Start
	host    agent.Host
	process *agent.Process
	limits  Provider

	stdinMu  sync.Mutex
	stdinErr error
	out      *queue[[]byte]
	answered *atomic.Bool

	work *queue[func()]
	// lastID is the id of the latest request to agy, and replies the ones that wait on its reply.
	lastID  int64
	replies map[int64]func(result, error)
	// ended is set once agy writes no more, so no reply comes.
	ended bool

	// failure is why the session did not start. ready is set once it did, and later holds what waits for it.
	failure error
	ready   bool
	later   []func()
	servers []mcpServer
	// server is the name agy knows the orchestrator server by, "" for a thread without one.
	server string
	// home is agy's home folder, which holds its own files for the session.
	home    string
	session session
	access  thread.Access
	// changing is the change of the access that waits on agy's answer, nil for none.
	changing *accessChange
	// replay is the check of a fork whose replay agy writes, nil when none does.
	replay *replay
	// commands is the list of commands last told, which agy sends again unchanged.
	commands string

	turn
	text *text
	asks []*ask
	// calls are the tool calls with no result yet, and finished the ids of the others: agy may tell of an end twice.
	calls    []*call
	finished map[string]bool
	// agents are the calls that started a subagent, and children the Agent call of each subagent that did something, ""
	// when more than one may be it.
	agents   []*subagent
	children map[string]string
}

func (c *connection) logf(format string, args ...any) {
	fmt.Fprintf(c.start.Echo, "host: "+format+"\n", args...)
}

func (c *connection) Wait() error {
	go c.read(c.process.Stdout)
	for {
		work, ok := c.work.pop()
		if !ok {
			break
		}
		work()
	}
	c.closeText()
	if c.ready {
		c.host.Ended()
	}
	c.end()
	c.out.close()
	err := c.process.Wait()
	c.stop()
	switch {
	case c.failure != nil:
		return c.failure
	case err == nil && !c.ready && c.ctx.Err() == nil:
		return errors.New("Antigravity exited before its session started")
	}
	return err
}

// end answers every request that waits with agy's exit.
func (c *connection) end() {
	c.ended = true
	waiting, later := c.replies, c.later
	c.replies, c.later = nil, nil
	for _, done := range waiting {
		done(nil, errExited)
	}
	for _, f := range later {
		f()
	}
}

func (c *connection) Answered() bool { return c.answered.Load() }

func (c *connection) Err() error {
	c.stdinMu.Lock()
	defer c.stdinMu.Unlock()
	return c.stdinErr
}

// do hands f to the goroutine that runs Wait.
func (c *connection) do(f func()) error {
	if err := c.Err(); err != nil {
		return err
	}
	if !c.work.push(f) {
		return errExited
	}
	return nil
}

// whenReady runs f once the session is ready, or agy has ended.
func (c *connection) whenReady(f func()) {
	if c.ready || c.ended {
		f()
		return
	}
	c.later = append(c.later, f)
}

func (c *connection) Allow(id string, input json.RawMessage) error {
	return c.do(func() {
		a := c.takeAsk(id)
		if a == nil {
			return
		}
		if a.form != nil {
			c.reply(a.request, a.form.accept(input))
		} else {
			c.allow(a)
		}
		c.rest(false)
		c.flush()
	})
}

func (c *connection) Deny(id, reason string) error {
	return c.do(func() {
		a := c.takeAsk(id)
		if a == nil {
			return
		}
		if a.form == nil {
			c.refuse(a, reason)
			return
		}
		answer, told := a.form.decline(reason)
		c.reply(a.request, answer)
		if told {
			reason = ""
		}
		c.denied(reason)
	})
}

var (
	errPlanOnly      = errors.New("This thread stays in plan mode")
	errAccessEarly   = errors.New("Change access once Antigravity has started")
	errAccessLate    = errors.New("Antigravity did not answer the change of access")
	errAccessChanged = errors.New("The access changed again before Antigravity answered")
)

// accessChange is a change of the access from was, whose outcome done gets once.
type accessChange struct {
	was   thread.Access
	done  func(error)
	timer *time.Timer
}

func (c *connection) SetAccess(a thread.Access, done func(error)) error {
	if c.start.PlanOnly && a != thread.Read {
		return errPlanOnly
	}
	limit := time.Now().Add(c.limits.accessLimit)
	return c.do(func() { c.setAccess(a, limit, done) })
}

// setAccess takes an access that allows less from the start, and one that allows more once agy has it. A change that
// failed never counts, also when agy takes it later.
func (c *connection) setAccess(a thread.Access, limit time.Time, done func(error)) {
	if !c.ready {
		done(errAccessEarly)
		return
	}
	c.failAccess(errAccessChanged)
	change := &accessChange{was: c.access, done: done}
	change.timer = c.after(time.Until(limit), func() {
		if c.changing == change {
			c.failAccess(errAccessLate)
		}
	})
	c.changing = change
	if a.Rank() < c.access.Rank() {
		c.access = a
	}
	c.setMode(c.session.id, a, func(err error) {
		if c.changing == change && err == nil && time.Now().After(limit) {
			c.failAccess(errAccessLate)
		}
		switch {
		case c.changing == change && err != nil:
			c.failAccess(err)
		case c.changing == change:
			c.changing = nil
			change.timer.Stop()
			c.access = a
			done(nil)
		case c.changing == nil && err == nil:
			c.setMode(c.session.id, c.access, func(err error) {
				if err != nil {
					c.logf("agy did not go back to its earlier mode: %v", err)
				}
			})
		}
	})
}

// failAccess undoes the change that waits on agy's answer, if there is one.
func (c *connection) failAccess(err error) {
	change := c.changing
	if change == nil {
		return
	}
	c.changing = nil
	change.timer.Stop()
	c.access = change.was
	change.done(err)
}

func (c *connection) SetOptions(ctx context.Context, settings map[string]any) error {
	var options []option
	for id, value := range settings {
		if id != effortOption {
			return fmt.Errorf("Antigravity has no setting %q", id)
		}
		options = append(options, option{id, value})
	}
	got := make(chan error, 1)
	if err := c.do(func() { c.whenReady(func() { c.setOptions(&c.session, options, func(err error) { got <- err }) }) }); err != nil {
		return err
	}
	select {
	case err := <-got:
		return err
	case <-ctx.Done():
		return errors.New("Antigravity did not answer")
	}
}

var (
	errNoFileRewind = &agent.Unsupported{Reason: "Antigravity cannot rewind files"}
	errNoUsage      = &agent.Unsupported{Reason: "Antigravity does not report plan usage in a thread"}
)

func (c *connection) RewindFiles(context.Context, string, bool) (agent.FileChanges, error) {
	return agent.FileChanges{}, errNoFileRewind
}

func (c *connection) RewindConversation(r agent.Rewind, done func(conversation string, err error)) error {
	return c.do(func() { c.whenReady(func() { c.rewind(r, done) }) })
}

func (c *connection) Usage(context.Context) (json.RawMessage, error) { return nil, errNoUsage }

// after runs f in time, unless the timer it returns is stopped or agy has ended by then.
func (c *connection) after(d time.Duration, f func()) *time.Timer {
	return time.AfterFunc(d, func() { c.work.push(f) })
}

func (c *connection) takeAsk(id string) *ask {
	i := slices.IndexFunc(c.asks, func(a *ask) bool { return a.id == id })
	if i < 0 {
		return nil
	}
	a := c.asks[i]
	c.asks = slices.Delete(c.asks, i, i+1)
	return a
}
