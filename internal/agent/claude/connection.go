package claude

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/prompts"
	"github.com/nednella/orchestrator/internal/thread"
)

// connection is one run of claude in stream-json. A claude that does not know ThinkingDisplay is started a second time
// without it, in the same run.
type connection struct {
	ctx   context.Context
	start agent.Start
	host  agent.Host
	// process is claude as it runs now; only Connect and Wait use it.
	process *agent.Process

	writeMu  sync.Mutex
	stdin    io.Writer
	stdinErr error
	// unanswered is what was written before claude wrote its first line, for a claude started again.
	unanswered [][]byte
	// spoke is set once claude has written its first line. The stdout reader sets it without writeMu: a write holds
	// writeMu while claude's stdin is full, which claude empties only as its stdout is read.
	spoke atomic.Bool
	reqID atomic.Int64
	// refusals are the answers to claude's asks to leave plan mode that are being written.
	refusals sync.WaitGroup

	mu sync.Mutex
	// ended is set once claude writes no more, so no reply comes.
	ended bool
	// replies are the control requests written to claude that wait on its reply, by request ID.
	replies map[string]func(chat.Event)
	// interrupted is the latest interrupt that claude has not answered yet.
	interrupted interruptRequest
}

// interruptRequest is an interrupt written to claude and the messages that were queued then.
type interruptRequest struct {
	id     string
	queued []string
}

// Connect starts claude and writes the initialize request, whose reply lists its commands.
func (c Provider) Connect(ctx context.Context, s agent.Start, h agent.Host) (agent.Connection, error) {
	process, err := agent.StartProcess(ctx, s)
	if err != nil {
		return nil, err
	}
	conn := &connection{ctx: ctx, start: s, host: h, process: process, stdin: process.Stdin, replies: map[string]func(chat.Event){}}
	if err := conn.write(Initialize(conn.nextID())); err != nil {
		conn.logf("initialize: %v", err)
	}
	return conn, nil
}

func (c *connection) logf(format string, args ...any) {
	fmt.Fprintf(c.start.Echo, "host: "+format+"\n", args...)
}

func (c *connection) Wait() error {
	err := c.run()
	if c.ctx.Err() == nil && c.refused(ThinkingDisplay) {
		if err = c.startAgain(ThinkingDisplay); err == nil {
			err = c.run()
		}
	}
	c.end()
	c.refusals.Wait()
	return err
}

// run reads claude's stdout until it ends, then waits for claude to exit. A claude that wrote a line is not started
// again, so nothing more comes from the end of its stdout but its exit.
func (c *connection) run() error {
	c.read(c.process.Stdout)
	if c.spoke.Load() {
		c.host.Ended()
		c.end()
	}
	return c.process.Wait()
}

// end refuses every later request and answers the ones that wait with claude's exit.
func (c *connection) end() {
	c.mu.Lock()
	c.ended = true
	waiting := c.replies
	c.replies = nil
	c.mu.Unlock()
	for id, done := range waiting {
		done(chat.Event{Kind: KindReply, ID: id, Error: true, Text: errExited.Error()})
	}
}

// refused reports whether claude, started with flag, failed before it wrote a line and named flag on stderr, as it does
// with a flag it does not know.
func (c *connection) refused(flag string) bool {
	return !c.spoke.Load() && slices.Contains(c.start.Argv, flag) && c.process.Failed() && strings.Contains(c.process.Stderr(), flag)
}

// startAgain starts claude again without flag, which it did not know, and gives it what was written to the first start:
// claude read none of it. It gives it while the caller reads claude's output, which claude writes as it reads, and holds
// writeMu until it has, so a later write comes after.
func (c *connection) startAgain(flag string) error {
	c.logf("claude does not know %s; starting it without", flag)
	c.host.Event(chat.Event{Kind: chat.KindStart, Text: flag})
	c.start.Argv = agent.WithoutFlag(c.start.Argv, flag)
	process, err := agent.StartProcess(c.ctx, c.start)
	if err != nil {
		return err
	}
	c.process = process
	c.writeMu.Lock()
	c.stdin = process.Stdin
	go func() {
		defer c.writeMu.Unlock()
		for _, line := range c.unanswered {
			if _, err := c.stdin.Write(line); err != nil {
				c.stdinErr = stdinClosed(err)
				return
			}
		}
	}()
	return nil
}

func (c *connection) read(stdout io.Reader) {
	r := bufio.NewReader(stdout)
	for {
		line, err := r.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			c.spoke.Store(true)
			c.handleLine(line)
		}
		if err == io.EOF {
			return
		}
		if err != nil {
			c.logf("read claude: %v", err)
			return
		}
	}
}

func (c *connection) handleLine(line []byte) {
	events, err := Parse(line)
	if err != nil {
		c.logf("%v", err)
		return
	}
	for _, e := range events {
		switch {
		case e.Kind == KindEcho:
			c.host.Taken(e.ID)
		case e.Kind == KindStillQueued:
			c.stillQueued(e.ID, e.Input)
		case e.Kind == KindReply:
			if done := c.take(e.ID); done != nil {
				done(e)
			}
		case e.Kind == chat.KindApproval && c.start.PlanOnly && e.Tool == exitPlanMode:
			c.refusals.Go(func() {
				if err := c.Deny(e.ID, prompts.PlanOnly(askTool)); err != nil {
					c.logf("refusing %s: %v", e.Tool, err)
				}
			})
		default:
			c.host.Event(e)
		}
	}
}

// exitPlanMode is the tool claude asks to leave plan mode with.
const exitPlanMode = "ExitPlanMode"

// stillQueued tells the host of each message that was queued when the interrupt request was written and that claude no
// longer holds: an interrupted turn can end without taking one in, and then no echo comes to end its wait.
func (c *connection) stillQueued(request string, held json.RawMessage) {
	var ids []string
	if err := json.Unmarshal(held, &ids); err != nil {
		c.logf("interrupt reply: %v", err)
		return
	}
	c.mu.Lock()
	if c.interrupted.id != request {
		c.mu.Unlock()
		return
	}
	dropped := slices.DeleteFunc(c.interrupted.queued, func(id string) bool { return slices.Contains(ids, id) })
	c.interrupted = interruptRequest{}
	c.mu.Unlock()
	c.host.Dropped(dropped)
}

func (c *connection) Answered() bool { return c.spoke.Load() }

func (c *connection) Err() error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.stdinErr
}

// write gives claude the line. After one failed write every later one fails without trying. Before claude has written a
// line, a write that fails is no error: claude may be started again, and given the line then.
func (c *connection) write(line []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.stdinErr != nil {
		return c.stdinErr
	}
	spoke := c.spoke.Load()
	if spoke {
		c.unanswered = nil
	} else {
		c.unanswered = append(c.unanswered, line)
	}
	if _, err := c.stdin.Write(line); err != nil && spoke {
		c.stdinErr = stdinClosed(err)
		return c.stdinErr
	}
	return nil
}

func stdinClosed(err error) error { return fmt.Errorf("claude's stdin is closed: %w", err) }

func (c *connection) nextID() string { return fmt.Sprintf("orc-%d", c.reqID.Add(1)) }

func (c *connection) Send(m agent.Message) error {
	return c.write(UserMessageWith(m.ID, m.Text, m.Images))
}

// Interrupt stops the turn. Claude answers with the messages it still holds, and runs them next by itself.
func (c *connection) Interrupt(queued []string) error {
	id := c.nextID()
	c.mu.Lock()
	c.interrupted = interruptRequest{id: id, queued: queued}
	c.mu.Unlock()
	return c.write(Interrupt(id))
}

func (c *connection) Allow(id string, input json.RawMessage) error { return c.write(Allow(id, input)) }

func (c *connection) Deny(id, reason string) error { return c.write(Deny(id, reason)) }

var (
	errExited            = errors.New("claude has exited")
	errNotInConversation = errors.New("Claude's conversation no longer holds this message")
	errStaleRewind       = errors.New("A message arrived since; look at the chat and edit again")
	errNoAnswer          = errors.New("Claude did not answer")
	errFilesUnknown      = errors.New("The files may have been put back; check them before you edit again")
	errNoUsage           = &agent.Unsupported{Reason: "This version of Claude Code does not report plan usage"}
	errNoFlags           = errors.New("This version of Claude Code cannot change these settings in a running thread")
	// errUnsupported is claude answering that it does not know a control request, as a Claude Code release from before
	// or after the one orchestrator was built for may.
	errUnsupported = &agent.Unsupported{Reason: "This version of Claude Code cannot rewind a thread"}
)

// noCheckpoints is why claude does not rewind the files of a thread that started without checkpoints.
const noCheckpoints = "This thread started before file checkpoints"

// unsupportedWords are what claude says when it does not serve a control request.
var unsupportedWords = []string{"Unsupported control request subtype", "does not handle control_request subtype", "is not supported in this context"}

// UnknownRequest says whether claude's error text for a control request says it does not know the request.
func UnknownRequest(text string) bool {
	return slices.ContainsFunc(unsupportedWords, func(w string) bool { return strings.Contains(text, w) })
}

// request writes the control request that line makes for a new request id. done gets claude's reply to it, or an error
// reply when claude ends without one; it is not called when request returns an error.
func (c *connection) request(line func(id string) []byte, done func(chat.Event)) (id string, err error) {
	id = c.nextID()
	c.mu.Lock()
	if c.ended {
		c.mu.Unlock()
		return "", errExited
	}
	c.replies[id] = done
	c.mu.Unlock()
	// A claude that ended during a write that failed has answered done already.
	if err := c.write(line(id)); err != nil && c.take(id) != nil {
		return "", err
	}
	return id, nil
}

// take is what waits on the reply to the request id, which then waits no more, nil when nothing does.
func (c *connection) take(id string) func(chat.Event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	done := c.replies[id]
	delete(c.replies, id)
	return done
}

// ask writes the control request that line makes and waits for claude's reply to it until ctx ends.
func (c *connection) ask(ctx context.Context, line func(id string) []byte) (chat.Event, error) {
	got := make(chan chat.Event, 1)
	id, err := c.request(line, func(r chat.Event) { got <- r })
	if err != nil {
		return chat.Event{}, err
	}
	select {
	case r := <-got:
		return known(r)
	case <-ctx.Done():
		c.take(id)
		return chat.Event{}, errNoAnswer
	}
}

// known is claude's reply r, or errUnsupported when it says claude does not know the request.
func known(r chat.Event) (chat.Event, error) {
	if r.Error && UnknownRequest(r.Text) {
		return chat.Event{}, errUnsupported
	}
	return r, nil
}

func (c *connection) SetAccess(a thread.Access, done func(error)) error {
	_, err := c.request(func(id string) []byte { return SetPermissionMode(id, chat.ModeOf(a)) }, func(r chat.Event) {
		if r.Error {
			done(errors.New(cmp.Or(r.Text, "Claude did not change its mode")))
			return
		}
		done(nil)
	})
	return err
}

// SetOptions asks claude to merge settings into the ones it runs with. It takes them in at once and uses them from its
// next turn. It prefixes its reasons with the request's name.
func (c *connection) SetOptions(ctx context.Context, settings map[string]any) error {
	r, err := c.ask(ctx, func(id string) []byte { return ApplyFlagSettings(id, settings) })
	switch {
	case errors.Is(err, errUnsupported):
		return errNoFlags
	case err != nil:
		return err
	case r.Error:
		return errors.New(cmp.Or(strings.TrimPrefix(r.Text, "apply_flag_settings: "), "Claude did not change its settings"))
	}
	return nil
}

func (c *connection) Usage(ctx context.Context) (json.RawMessage, error) {
	r, err := c.ask(ctx, GetUsage)
	switch {
	case errors.Is(err, errUnsupported):
		return nil, errNoUsage
	case err != nil:
		return nil, err
	case r.Error:
		return nil, errors.New(cmp.Or(r.Text, "Claude did not report its usage"))
	case len(r.Input) == 0:
		return nil, errors.New("Claude's usage answer was empty")
	}
	return r.Input, nil
}

func (c *connection) RewindFiles(ctx context.Context, id string, dryRun bool) (agent.FileChanges, error) {
	r, err := c.ask(ctx, func(req string) []byte { return RewindFiles(req, id, dryRun) })
	if errors.Is(err, errNoAnswer) && !dryRun {
		return agent.FileChanges{}, errFilesUnknown
	}
	if err != nil {
		return agent.FileChanges{}, err
	}
	var a struct {
		CanRewind    bool     `json:"canRewind"`
		Error        string   `json:"error"`
		FilesChanged []string `json:"filesChanged"`
		Insertions   int      `json:"insertions"`
		Deletions    int      `json:"deletions"`
	}
	_ = json.Unmarshal(r.Input, &a)
	if r.Error || !a.CanRewind {
		return agent.FileChanges{Files: []string{}, Reason: filesRefused(cmp.Or(r.Text, a.Error))}, nil
	}
	if a.FilesChanged == nil {
		a.FilesChanged = []string{}
	}
	return agent.FileChanges{Files: a.FilesChanged, Insertions: a.Insertions, Deletions: a.Deletions}, nil
}

// filesRefused is why claude did not rewind the files, in words for the owner. Claude keeps no checkpoint for a thread
// started without them, nor for a message sent before they were on.
func filesRefused(reason string) string {
	if strings.Contains(reason, "File rewinding is not enabled") || strings.Contains(reason, "No file checkpoint found") {
		return noCheckpoints
	}
	return cmp.Or(reason, "Claude did not rewind the files")
}

func (c *connection) RewindConversation(r agent.Rewind, done func(text string, err error)) error {
	_, err := c.request(func(id string) []byte { return RewindConversation(id, r.Message, r.Latest) }, func(e chat.Event) {
		done(conversationRewound(e))
	})
	return err
}

// conversationRewound is the message's text when claude's reply r says the conversation rewound, else why it did not.
func conversationRewound(r chat.Event) (string, error) {
	r, err := known(r)
	if err != nil {
		return "", err
	}
	if r.Error {
		return "", errors.New(cmp.Or(r.Text, "Claude did not rewind the conversation"))
	}
	var a struct {
		Rewound     bool   `json:"rewound"`
		PrefillText string `json:"prefillText"`
		Reason      string `json:"reason"`
		Error       string `json:"error"`
	}
	_ = json.Unmarshal(r.Input, &a)
	if a.Rewound {
		return a.PrefillText, nil
	}
	switch a.Reason {
	case "stale_target", "unseen_later_turn":
		return "", errStaleRewind
	case "turn_running":
		return "", agent.ErrEditDuringTurn
	case "target_not_found":
		return "", errNotInConversation
	}
	return "", errors.New(cmp.Or(a.Error, "Claude did not rewind the conversation"))
}
