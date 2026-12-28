// Package host runs one thread's Claude headless, keeps its chat log and serves a unix socket the app and the orchestrator command talk to.
package host

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/nednella/orchestrator/internal/agent/claude"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/folder"
	"github.com/nednella/orchestrator/internal/mcp"
	"github.com/nednella/orchestrator/internal/prompts"
)

type Config struct {
	Log, Socket, Dir string
	Argv, Env        []string
	Echo             io.Writer
	// Interrupts interrupts Claude's turn at each signal, as the socket's interrupt op does.
	Interrupts <-chan os.Signal
	// RequestTimeout is how long the host waits for Claude's reply to a request, and for a client's request to be
	// written, and StopGrace how long Claude has to exit after SIGTERM before it gets SIGKILL. Zero is the default of
	// 10 and 5 seconds; a test shortens them.
	RequestTimeout, StopGrace time.Duration
	// PlanOnly keeps Claude in plan mode, as an orchestrator runs: the host refuses its ExitPlanMode and any mode op but
	// plan.
	PlanOnly bool
}

const (
	stopGrace      = 5 * time.Second
	requestTimeout = 10 * time.Second
	shutdownGrace  = time.Second
	echoWidth      = 200
	// subscriberBuffer is how many events a subscriber may fall behind before it is dropped.
	subscriberBuffer = 1024
)

// MaxImage is the largest image file the host sends: its base64 is exactly 5 MB, the API's limit.
const MaxImage = 3932160

var imageTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// message is a message the user sends: its text, the paths of its images and the thread it is from, "" for the owner or
// the app. A thread's message, framed for Claude, logs its bare words as body, and result marks a child's result.
type message struct {
	text   string
	files  []string
	from   string
	body   string
	result bool
}

// event is the message as a user or queued event of the log, under the id.
func (m message) event(kind chat.Kind, id string) chat.Event {
	return chat.Event{Kind: kind, ID: id, Text: m.text, Files: m.files, From: m.from, Body: m.body, Result: m.result}
}

// unsent is the event that says the message id never reached Claude, with the words the chat shows of it.
func (m message) unsent(id string) chat.Event {
	return chat.Event{Kind: chat.KindUnsent, ID: id, Text: m.text, From: m.from, Body: m.body, Result: m.result}
}

// interruptRequest is an interrupt written to Claude and the messages that were queued then.
type interruptRequest struct {
	id     string
	queued []string
}

type subscriber struct {
	ch   chan chat.Event
	conn net.Conn
	// mark is the newest Seq in the log when the subscriber was added: the replay sends up to it, ch carries the rest.
	mark int64
}

type host struct {
	requestTimeout, stopGrace time.Duration

	logPath string
	log     *chat.Log
	echo    io.Writer

	echoMu           sync.Mutex
	echoConversation string  // the thread id the echo showed last
	echoTotal        float64 // Claude's running cost at the last turn's end

	stdinMu  sync.Mutex
	stdin    io.Writer
	stdinErr error
	// unanswered is what the host wrote before Claude wrote its first line, for a Claude started again, and unreached
	// the messages in it, which a Claude that fails then never read.
	unanswered [][]byte
	unreached  []chat.Event
	// spoke is set once Claude has written its first line. The stdout reader sets it without stdinMu: a send holds
	// stdinMu while Claude's stdin is full, which Claude empties only as the host reads its stdout.
	spoke atomic.Bool
	reqID atomic.Int64

	handlers sync.WaitGroup

	mu        sync.Mutex
	closed    bool
	exited    bool
	subs      map[*subscriber]struct{}
	conns     map[net.Conn]struct{}
	approvals []chat.Event // in the order Claude asked, as chat.Waiting keeps them
	// subagentCalls are the calls of subagents that have no result yet, each to the Agent call of its subagent: an
	// approval names the subagent that asks by its task id, which only a task in the background has, so a subagent
	// Claude waits on is found by the call.
	subagentCalls map[string]string
	// turnOpen is set from writing a user line, from Claude taking in a queued one, or from Claude starting a turn of
	// its own, until the turn ends.
	turnOpen bool
	// tasks are what Claude runs in the background, beside its turns and after them.
	tasks chat.Tasks
	// queued holds the messages written during a turn that Claude has not taken in yet. Claude runs one written during
	// a turn's last step as a turn of its own after that turn ends, so the host stays busy while any is left.
	queued map[string]message
	// interrupted is the latest interrupt that Claude has not answered yet.
	interrupted interruptRequest
	// replies are the control requests written to Claude that wait on its reply, by request ID.
	replies map[string]chan chat.Event
	// mode is the permission mode the log holds last, "" until Claude reports one.
	mode string
	// accessNote is what Claude must learn of the access the owner switched to; its next message carries it, since the
	// system prompt it started with cannot change. It is not logged.
	accessNote string
	// holding is set once the host answered a hold as idle, before a restart: it takes no more input.
	holding bool
	// plannedStop is why the app said it stops the host, chat.StopSettle or chat.StopRestart, "" until it says so; the
	// exit is then logged as that stop, with stopText as its Text, and not as an error.
	plannedStop, stopText string
	// prompts are the user's messages that Claude's conversation holds, oldest first, as chat.Prompts folds the log.
	prompts []string
	// rewinding is set while a rewind runs: the host then takes no message and no mode change.
	rewinding bool
	// planOnly keeps Claude in plan mode: Config.PlanOnly.
	planOnly bool
}

// Run starts Claude and serves the socket until Claude exits, then returns Claude's exit error. Cancelling ctx stops Claude and the processes it started: SIGTERM, then SIGKILL after 5 s.
func Run(ctx context.Context, c Config) error {
	if len(c.Argv) == 0 {
		return errors.New("host: no command to run")
	}
	log, err := chat.OpenLog(c.Log)
	if err != nil {
		return err
	}
	// The run's start is logged before anyone can connect, so a reader that reached the socket finds it in the log.
	if _, err := log.Append(chat.Event{Kind: chat.KindStart}); err != nil {
		log.Close()
		return err
	}
	logged, err := chat.ReadLog(c.Log, 0, chat.PromptKinds...)
	if err != nil {
		log.Close()
		return err
	}
	var prompts []string
	for _, e := range logged {
		prompts = chat.Prompts(prompts, e)
	}
	ln, err := listen(c.Socket)
	if err != nil {
		log.Close()
		return err
	}
	echo := c.Echo
	if echo == nil {
		echo = io.Discard
	}
	h := &host{
		requestTimeout: cmp.Or(c.RequestTimeout, requestTimeout),
		stopGrace:      cmp.Or(c.StopGrace, stopGrace),
		logPath:        c.Log,
		log:            log,
		echo:           &lockedWriter{w: echo},
		subs:           map[*subscriber]struct{}{},
		conns:          map[net.Conn]struct{}{},
		queued:         map[string]message{},
		replies:        map[string]chan chat.Event{},
		prompts:        prompts,
		planOnly:       c.PlanOnly,

		subagentCalls: map[string]string{},
	}
	defer h.shutdown(ln)

	run, err := h.start(ctx, c, c.Argv)
	if err != nil {
		h.publishExit(err)
		return err
	}
	h.stdinMu.Lock()
	h.stdin = run.stdin
	h.stdinMu.Unlock()
	if err := h.write(claude.Initialize(h.nextID())); err != nil {
		fmt.Fprintf(h.echo, "host: initialize: %v\n", err)
	}
	h.handlers.Add(1)
	go h.serve(ln)
	err = run.wait(h)
	if ctx.Err() == nil && h.refused(run, claude.ThinkingDisplay) {
		run, err = h.startAgain(ctx, c, claude.WithoutFlag(c.Argv, claude.ThinkingDisplay), claude.ThinkingDisplay)
		if err == nil {
			err = run.wait(h)
		}
	}
	if !h.spoke.Load() {
		h.notReached()
	}
	h.mu.Lock()
	h.exited = true
	h.mu.Unlock()
	h.publishExit(err)
	return err
}

// notReached tells that the messages sent before Claude's first line did not reach it: Claude has ended without one.
func (h *host) notReached() {
	h.stdinMu.Lock()
	unreached := h.unreached
	h.stdinMu.Unlock()
	for _, e := range unreached {
		h.mu.Lock()
		delete(h.queued, e.ID)
		h.mu.Unlock()
		e.Error = true
		if _, err := h.publish(e); err != nil {
			fmt.Fprintf(h.echo, "host: %v\n", err)
		}
	}
}

// claudeRun is one start of Claude. stderr keeps the start of what Claude wrote there, which names a flag it does not
// know.
type claudeRun struct {
	cmd    *exec.Cmd
	stdin  io.Writer
	stdout io.Reader
	waited chan struct{}
	stderr *headBuffer
	argv   []string
}

// start starts Claude with argv.
func (h *host) start(ctx context.Context, c Config, argv []string) (*claudeRun, error) {
	run := &claudeRun{cmd: exec.Command(argv[0], argv[1:]...), waited: make(chan struct{}), stderr: &headBuffer{max: 4096}, argv: argv}
	run.cmd.Dir = c.Dir
	run.cmd.Env = c.Env
	run.cmd.Stderr = io.MultiWriter(h.echo, run.stderr)
	run.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	run.cmd.WaitDelay = h.stopGrace
	var err error
	if run.stdin, err = run.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	if run.stdout, err = run.cmd.StdoutPipe(); err != nil {
		return nil, err
	}
	if err := run.cmd.Start(); err != nil {
		return nil, err
	}
	go stopOnCancel(ctx, run.cmd.Process.Pid, run.waited, h.stopGrace)
	go h.interruptOn(c.Interrupts, run.waited)
	return run, nil
}

// startAgain starts Claude again with argv, without the flag the first start had and Claude did not know, and gives it
// what the host wrote to the first start: Claude read none of it. It gives it while the caller reads Claude's output,
// which Claude writes as it reads, and holds stdinMu until it has, so a later write comes after.
func (h *host) startAgain(ctx context.Context, c Config, argv []string, flag string) (*claudeRun, error) {
	fmt.Fprintf(h.echo, "host: claude does not know %s; starting it without\n", flag)
	if _, err := h.publish(chat.Event{Kind: chat.KindStart, Text: flag}); err != nil {
		fmt.Fprintf(h.echo, "host: %v\n", err)
	}
	run, err := h.start(ctx, c, argv)
	if err != nil {
		return nil, err
	}
	h.stdinMu.Lock()
	h.stdin = run.stdin
	go func() {
		defer h.stdinMu.Unlock()
		for _, line := range h.unanswered {
			if _, err := h.stdin.Write(line); err != nil {
				h.stdinErr = fmt.Errorf("claude's stdin is closed: %w", err)
				return
			}
		}
	}()
	return run, nil
}

// wait reads Claude's stdout until it ends, then waits for Claude to exit. A Claude that wrote a line is not started
// again, so from the end of its stdout the host takes nothing more but its exit.
func (r *claudeRun) wait(h *host) error {
	h.read(r.stdout)
	if h.spoke.Load() {
		h.mu.Lock()
		h.exited = true
		h.mu.Unlock()
	}
	err := r.cmd.Wait()
	close(r.waited)
	return err
}

// refused reports whether the run's Claude, started with flag, failed before it wrote a line and named flag on stderr,
// as Claude does with a flag it does not know.
func (h *host) refused(r *claudeRun, flag string) bool {
	return !h.spoke.Load() && slices.Contains(r.argv, flag) && !r.cmd.ProcessState.Success() && strings.Contains(r.stderr.String(), flag)
}

// headBuffer keeps the first max bytes written to it.
type headBuffer struct {
	buf bytes.Buffer
	max int
}

func (b *headBuffer) Write(p []byte) (int, error) {
	if room := b.max - b.buf.Len(); room > 0 {
		b.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

func (b *headBuffer) String() string { return b.buf.String() }

// stopOnCancel stops Claude's whole process group when ctx ends: SIGTERM, then SIGKILL after the grace. The group takes in a process Claude started that still holds its stdout, which would keep Run reading.
func stopOnCancel(ctx context.Context, pid int, waited <-chan struct{}, grace time.Duration) {
	select {
	case <-ctx.Done():
	case <-waited:
		return
	}
	syscall.Kill(-pid, syscall.SIGTERM)
	select {
	case <-waited:
	case <-time.After(grace):
		syscall.Kill(-pid, syscall.SIGKILL)
	}
}

var errExited = errors.New("claude has exited")

// publishExit logs Claude's exit. One the app said it would make is that stop and no error, though Claude exits on the
// signal it got; any other is logged as it came.
func (h *host) publishExit(err error) {
	h.stopTasks()
	e := chat.Event{Kind: chat.KindExit}
	h.mu.Lock()
	planned, text := h.plannedStop, h.stopText
	h.mu.Unlock()
	switch {
	case planned != "":
		e.Stop, e.Text = planned, text
	case err != nil:
		e.Text = err.Error()
		e.Error = true
	}
	if _, err := h.publish(e); err != nil {
		fmt.Fprintf(h.echo, "host: %v\n", err)
	}
}

// stopTasks logs the end of each task Claude left running when it exited: they ended with it.
func (h *host) stopTasks() {
	h.mu.Lock()
	var stopped []chat.Event
	for _, t := range h.tasks.Open() {
		e, err := h.logLocked(chat.Event{Kind: chat.KindTaskEnd, ID: t.ID, Parent: t.Call, Error: true, Stop: chat.TaskStopped})
		if err != nil {
			fmt.Fprintf(h.echo, "host: %v\n", err)
			continue
		}
		stopped = append(stopped, e)
	}
	h.mu.Unlock()
	for _, e := range stopped {
		h.echoEvent(e)
	}
}

// shutdown stops taking connections, ends every stream once it has sent what it holds, and closes the log.
func (h *host) shutdown(ln net.Listener) {
	ln.Close()
	h.mu.Lock()
	h.closed = true
	for s := range h.subs {
		delete(h.subs, s)
		close(s.ch)
	}
	h.mu.Unlock()

	done := make(chan struct{})
	go func() {
		h.handlers.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(shutdownGrace):
		h.mu.Lock()
		for conn := range h.conns {
			conn.Close()
		}
		h.mu.Unlock()
		<-done
	}
	h.log.Close()
}

func (h *host) read(stdout io.Reader) {
	r := bufio.NewReader(stdout)
	for {
		line, err := r.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			h.spoke.Store(true)
			h.handleLine(line)
		}
		if err == io.EOF {
			return
		}
		if err != nil {
			fmt.Fprintf(h.echo, "host: read claude: %v\n", err)
			return
		}
	}
}

func (h *host) handleLine(line []byte) {
	events, err := claude.Parse(line)
	if err != nil {
		fmt.Fprintf(h.echo, "host: %v\n", err)
		return
	}
	for _, e := range events {
		switch e.Kind {
		case claude.KindEcho:
			h.echoed(e.ID)
			continue
		case claude.KindStillQueued:
			h.stillQueued(e.ID, e.Input)
			continue
		case claude.KindReply:
			h.replied(e)
			continue
		case chat.KindMode:
			h.modeIs(e.Text)
			continue
		case chat.KindApproval:
			if h.allowsOrchestratorTool(e.Tool) {
				h.allowOrchestratorTool(e)
				continue
			}
			if h.planOnly && e.Tool == "ExitPlanMode" {
				h.refusePlanExit(e)
				continue
			}
		}
		if _, err := h.publish(e); err != nil {
			fmt.Fprintf(h.echo, "host: %v\n", err)
		}
	}
}

// allowsOrchestratorTool says whether the host answers Claude's ask to run tool itself: in plan mode Claude asks for a tool
// that changes things even when it is allowed. Every thread runs the orchestrator tools a Read thread may; the ones only a
// thread that writes may run, it runs once Claude reports a mode other than plan, so a Read thread asks the owner for
// them. Only the tools orchestrator serves are answered so, never another tool of a server that is also named orchestrator.
func (h *host) allowsOrchestratorTool(tool string) bool {
	name := claude.Provider{}.OrchestratorTool(tool)
	if slices.Contains(mcp.ReadNames(), name) {
		return true
	}
	if !slices.Contains(mcp.Names(), name) {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.mode != "" && h.mode != "plan"
}

// allowOrchestratorTool answers Claude's ask to run an orchestrator tool with yes, and logs nothing.
func (h *host) allowOrchestratorTool(e chat.Event) {
	if err := h.write(claude.Allow(e.ID, e.Input)); err != nil {
		fmt.Fprintf(h.echo, "host: allowing %s: %v\n", e.Tool, err)
	}
}

// refusePlanExit answers Claude's ask to leave plan mode with no, and logs nothing: a plan-only thread edits nothing.
func (h *host) refusePlanExit(e chat.Event) {
	if err := h.write(claude.Deny(e.ID, prompts.PlanOnly())); err != nil {
		fmt.Fprintf(h.echo, "host: refusing %s: %v\n", e.Tool, err)
	}
}

// publish logs e and hands it to every subscriber.
func (h *host) publish(e chat.Event) (chat.Event, error) {
	h.mu.Lock()
	e, err := h.appendLocked(e)
	h.mu.Unlock()
	if err != nil {
		return chat.Event{}, err
	}
	h.echoEvent(e)
	return e, nil
}

// appendLocked must be called with h.mu held. Logging and fan-out both happen under h.mu, so a subscriber added in between sees e in the log or on its channel, never both and never neither. Once Claude's stdout has ended, only the exit event is taken.
func (h *host) appendLocked(e chat.Event) (chat.Event, error) {
	if h.exited && e.Kind != chat.KindExit {
		return chat.Event{}, errExited
	}
	return h.logLocked(e)
}

// logLocked logs e and hands it on, as appendLocked does, whether or not Claude has exited.
func (h *host) logLocked(e chat.Event) (chat.Event, error) {
	named := h.tasks.Named(e)
	if call, ok := h.subagentCalls[e.Parent]; ok && e.Kind == chat.KindApproval && named.Agent == e.Agent {
		named.Agent = call
	}
	e, err := h.log.Append(named)
	if err != nil {
		return chat.Event{}, err
	}
	h.prompts = chat.Prompts(h.prompts, e)
	h.approvals = chat.Waiting(h.approvals, e, &h.tasks)
	if task, ok := h.tasks.See(e); ok && task.ReportedAlone(e) {
		h.turnOpen = true
	}
	if e.Agent == "" && startsTurn(e.Kind) {
		h.turnOpen = true
	}
	switch e.Kind {
	case chat.KindToolUse:
		if e.Agent != "" {
			h.subagentCalls[e.ID] = e.Agent
		}
	case chat.KindToolResult:
		delete(h.subagentCalls, e.Parent)
	case chat.KindTurnEnd:
		h.turnOpen = false
	case chat.KindExit:
		h.exited = true
		clear(h.subagentCalls)
		for id, ch := range h.replies {
			ch <- chat.Event{Kind: claude.KindReply, ID: id, Error: true, Text: errExited.Error()}
			delete(h.replies, id)
		}
	}
	for s := range h.subs {
		select {
		case s.ch <- e:
		default:
			delete(h.subs, s)
			close(s.ch)
			s.conn.Close()
		}
	}
	return e, nil
}

// startsTurn reports whether Claude's own output of kind comes only in a turn: one Claude starts of its own, to tell of
// a task's end, opens with it.
func startsTurn(kind chat.Kind) bool {
	switch kind {
	case chat.KindDelta, chat.KindThinking, chat.KindThought, chat.KindMessage, chat.KindToolUse:
		return true
	}
	return false
}

// echoEvent shows e in the pane. Claude sends its session id at every turn and its running cost at every turn's end,
// so the echo shows the id only when it changes and the cost as the turn's own; a total below the last starts a new
// count, and a result with no cost shows none and keeps the count.
func (h *host) echoEvent(e chat.Event) {
	if !e.Persisted() || e.Kind == chat.KindCommands {
		return
	}
	h.echoMu.Lock()
	defer h.echoMu.Unlock()
	switch e.Kind {
	case chat.KindInit:
		if e.ID == h.echoConversation {
			return
		}
		h.echoConversation = e.ID
	case chat.KindTurnEnd:
		if total := e.Cost; total > 0 {
			if total >= h.echoTotal {
				e.Cost -= h.echoTotal
			}
			h.echoTotal = total
		}
	}
	fmt.Fprintln(h.echo, echoLine(e))
}

func (h *host) write(line []byte) error {
	h.stdinMu.Lock()
	defer h.stdinMu.Unlock()
	return h.writeLocked(line)
}

// writeLocked must be called with stdinMu held. After one failed write every later one fails without trying, so a send can refuse before it logs anything.
// Before Claude has written a line, a write that fails is no error: Claude may be started again, and given the line then.
func (h *host) writeLocked(line []byte) error {
	if h.stdinErr != nil {
		return h.stdinErr
	}
	spoke := h.spoke.Load()
	if spoke {
		h.unanswered = nil
	} else {
		h.unanswered = append(h.unanswered, line)
	}
	if _, err := h.stdin.Write(line); err != nil && spoke {
		h.stdinErr = fmt.Errorf("claude's stdin is closed: %w", err)
		return h.stdinErr
	}
	return nil
}

// interruptOn interrupts Claude's turn at each signal until done closes.
func (h *host) interruptOn(signals <-chan os.Signal, done <-chan struct{}) {
	for {
		select {
		case <-signals:
			if err := h.interrupt("", ""); err != nil {
				fmt.Fprintf(h.echo, "host: interrupt: %v\n", err)
			}
		case <-done:
			return
		}
	}
}

func (h *host) nextID() string {
	return fmt.Sprintf("orc-%d", h.reqID.Add(1))
}

func (h *host) serve(ln net.Listener) {
	defer h.handlers.Done()
	for {
		conn, err := ln.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			fmt.Fprintf(h.echo, "host: accept: %v\n", err)
			time.Sleep(50 * time.Millisecond)
			continue
		}
		if !h.track(conn) {
			conn.Close()
			continue
		}
		go h.handle(conn)
	}
}

func (h *host) track(conn net.Conn) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return false
	}
	h.conns[conn] = struct{}{}
	h.handlers.Add(1)
	return true
}

func (h *host) handle(conn net.Conn) {
	defer h.handlers.Done()
	defer func() {
		h.mu.Lock()
		delete(h.conns, conn)
		h.mu.Unlock()
		conn.Close()
	}()
	conn.SetReadDeadline(time.Now().Add(h.requestTimeout))
	line, err := bufio.NewReader(io.LimitReader(conn, maxRequest+1)).ReadBytes('\n')
	if err != nil {
		if len(line) > maxRequest {
			writeReply(conn, "", errors.New("request is over 1 MB"))
		}
		return
	}
	conn.SetReadDeadline(time.Time{})
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		writeReply(conn, "", fmt.Errorf("bad request: %w", err))
		return
	}
	switch req.Op {
	case opSubscribe:
		h.subscribe(conn, req.After)
		return
	case opHold:
		writeJSON(conn, reply{OK: true, Busy: !h.hold()})
		return
	case opRewindPreview:
		changes, err := h.previewRewind(req.ID, req.Within)
		writeAnswer(conn, reply{Changes: &changes}, err)
		return
	case opRewind:
		prefill, err := h.rewind(req.ID, req.Within)
		writeAnswer(conn, reply{Prefill: prefill}, err)
		return
	case opUsage:
		usage, err := h.usage()
		writeAnswer(conn, reply{Usage: usage}, err)
		return
	}
	id, err := h.do(req)
	writeReply(conn, id, err)
}

// do runs one request and returns the id a send logged its message under.
func (h *host) do(req request) (string, error) {
	switch req.Op {
	case opSend:
		return h.send(message{text: req.Text, files: req.Files, from: req.From, body: req.Body, result: req.Result})
	case opSendNow:
		if req.ID == "" {
			return "", errors.New("send_now needs the id of a queued message")
		}
		return "", h.interrupt(req.ID, req.From)
	case opDraft:
		_, err := h.publish(chat.Event{Kind: chat.KindDraft, Text: req.Text})
		return "", err
	case opInterrupt:
		return "", h.interrupt("", req.From)
	case opAnswer:
		return "", h.answer(req.ID, req.Allow, req.Message, req.Input)
	case opMode:
		return "", h.setMode(req.Mode)
	case opFlags:
		return "", h.applyFlags(req.Settings)
	case opStop:
		return "", h.planStop(req.Reason, req.Text)
	case opRelease:
		h.release()
		return "", nil
	}
	return "", unknownOp(req.Op)
}

// unknownOp is the host's refusal of an op it does not know, which a host from an older build also gives.
func unknownOp(op string) error { return fmt.Errorf("unknown op %q", op) }

// send gives the message to Claude and returns its id.
// While an approval waits, the owner's message denies each waiting tool with the text, and the paths of its images, as
// the reason and is not written as a message, and a thread's is refused: only the owner answers an approval. While a turn runs, it is logged as queued
// and written at once: Claude takes it in at the turn's next step, or runs it as its own turn after this one, and its
// echo then logs it as the user's. Logging and writing happen under stdinMu, so the log and stdin hold messages in the
// same order. The lock order is stdinMu, then h.mu.
func (h *host) send(m message) (string, error) {
	images, err := readImages(m.files)
	if err != nil {
		return "", err
	}
	id := newMessageID()
	h.stdinMu.Lock()
	defer h.stdinMu.Unlock()
	if h.stdinErr != nil {
		return "", h.stdinErr
	}
	h.mu.Lock()
	if h.holding {
		h.mu.Unlock()
		return "", errRestarting
	}
	if h.rewinding {
		h.mu.Unlock()
		return "", errRewinding
	}
	lines, logged, err := h.sendLocked(id, m, images)
	h.mu.Unlock()
	for _, e := range logged {
		h.echoEvent(e)
	}
	for _, line := range lines {
		if werr := h.writeLocked(line); werr != nil {
			return "", werr
		}
	}
	if err != nil {
		return "", err
	}
	if !h.spoke.Load() {
		h.unreached = append(h.unreached, m.unsent(id))
	}
	return id, nil
}

// sendLocked must be called with stdinMu and h.mu held. It logs the message and returns the lines to write for what it
// logged, also when it fails partway.
func (h *host) sendLocked(id string, m message, images []claude.Image) (lines [][]byte, logged []chat.Event, err error) {
	log := func(e chat.Event) error {
		e, err := h.appendLocked(e)
		if err == nil {
			logged = append(logged, e)
		}
		return err
	}
	if len(h.approvals) > 0 {
		if m.from != "" {
			return nil, nil, errApprovalWaits
		}
		// The text denies every approval that waits. When only subagents ask, it answers the first of them and starts no
		// turn of the thread's own Claude.
		parent, agent := h.approvals[0].ID, h.approvals[0].Agent
		for len(h.approvals) > 0 {
			a := h.approvals[0]
			if a.Agent == "" {
				agent = ""
			}
			if err := log(chat.Event{Kind: chat.KindAnswer, ID: a.ID, Text: "deny"}); err != nil {
				return lines, logged, err
			}
			lines = append(lines, claude.Deny(a.ID, prompts.Denied(m.text, m.files)))
		}
		return lines, logged, log(chat.Event{Kind: chat.KindUser, ID: id, Text: m.text, Files: m.files, Parent: parent, Agent: agent})
	}
	text := m.text
	if h.accessNote != "" {
		text = prompts.AccessChange(h.accessNote, text)
		h.accessNote = ""
	}
	line := claude.UserMessageWith(id, text, images)
	if h.turnOpen || len(h.queued) > 0 {
		if err := log(m.event(chat.KindQueued, id)); err != nil {
			return nil, logged, err
		}
		h.queued[id] = m
		return [][]byte{line}, logged, nil
	}
	if err := log(m.event(chat.KindUser, id)); err != nil {
		return nil, logged, err
	}
	h.turnOpen = true
	return [][]byte{line}, logged, nil
}

// echoed handles Claude taking in the user message id. A queued one is logged as the user's now, and its turn is open:
// Claude may run it as a turn of its own after the turn it was written during.
func (h *host) echoed(id string) {
	h.mu.Lock()
	m, ok := h.queued[id]
	if !ok {
		h.mu.Unlock()
		return
	}
	delete(h.queued, id)
	h.turnOpen = true
	e, err := h.appendLocked(m.event(chat.KindUser, id))
	h.mu.Unlock()
	if err != nil {
		fmt.Fprintf(h.echo, "host: %v\n", err)
		return
	}
	h.echoEvent(e)
}

// interrupt logs an interrupt and writes it; from is the thread that asked for it, "" for the owner. With queued set,
// it is Send now for that queued message: Claude answers the interrupt with the messages it still holds and runs them
// next, so the message is not written again.
func (h *host) interrupt(queued, from string) error {
	h.stdinMu.Lock()
	defer h.stdinMu.Unlock()
	if h.stdinErr != nil {
		return h.stdinErr
	}
	h.mu.Lock()
	if _, ok := h.queued[queued]; queued != "" && !ok {
		h.mu.Unlock()
		return fmt.Errorf("no queued message %s", queued)
	}
	// With the turn over, Claude runs the queued messages by itself, and an interrupt would stop that turn before it
	// takes them in.
	if queued != "" && !h.turnOpen {
		h.mu.Unlock()
		return nil
	}
	e, err := h.appendLocked(chat.Event{Kind: chat.KindInterrupt, ID: queued, From: from})
	if err != nil {
		h.mu.Unlock()
		return err
	}
	req := h.nextID()
	h.interrupted = interruptRequest{id: req, queued: slices.Collect(maps.Keys(h.queued))}
	h.mu.Unlock()
	h.echoEvent(e)
	return h.writeLocked(claude.Interrupt(req))
}

// stillQueued drops each message that was queued when the interrupt request was written and that Claude no longer
// holds, and logs it unsent: an interrupted turn can end without taking one in, and then no echo comes to end its wait.
func (h *host) stillQueued(request string, held json.RawMessage) {
	var ids []string
	if err := json.Unmarshal(held, &ids); err != nil {
		fmt.Fprintf(h.echo, "host: interrupt reply: %v\n", err)
		return
	}
	h.mu.Lock()
	if h.interrupted.id != request {
		h.mu.Unlock()
		return
	}
	var unsent []chat.Event
	for _, id := range h.interrupted.queued {
		m, ok := h.queued[id]
		if !ok || slices.Contains(ids, id) {
			continue
		}
		delete(h.queued, id)
		e, err := h.appendLocked(m.unsent(id))
		if err != nil {
			fmt.Fprintf(h.echo, "host: %v\n", err)
			continue
		}
		unsent = append(unsent, e)
	}
	h.interrupted = interruptRequest{}
	h.mu.Unlock()
	for _, e := range unsent {
		h.echoEvent(e)
	}
}

var (
	errModeDuringTurn     = errors.New("Change access when the turn ends")
	errPlanOnly           = errors.New("An orchestrator stays in plan mode")
	errRestarting         = errors.New("This thread is restarting")
	errModeWhileSubagents = errors.New("Change access when the subagents end")
	errRewinding          = errors.New("This thread is rewinding")
	errEditDuringTurn     = errors.New("Edit when the turn ends")
	errNotInConversation  = errors.New("Claude's conversation no longer holds this message")
	errNoCheckpoints      = errors.New("This thread started before file checkpoints")
	errStaleRewind        = errors.New("A message arrived since; look at the chat and edit again")
	errNoAnswer           = errors.New("Claude did not answer")
	errAnswerLate         = errors.New("Claude has not answered yet; the chat updates when it does")
	errFilesUnknown       = errors.New("The files may have been put back; check them before you edit again")
	errApprovalWaits      = errors.New("This thread waits on an approval")
	errNoUsage            = errors.New("This version of Claude Code does not report plan usage")
	errNoFlags            = errors.New("This version of Claude Code cannot change these settings in a running thread")
	// errUnsupported is Claude answering that it does not know a control request, as a Claude Code release from before
	// or after the one orchestrator was built for may.
	errUnsupported = errors.New("This version of Claude Code cannot rewind a thread")
)

// unsupportedWords are what Claude says when it does not serve a control request.
var unsupportedWords = []string{"Unsupported control request subtype", "does not handle control_request subtype", "is not supported in this context"}

// hold says whether the host is idle and, when it is, holds it: every later send, answer and mode change is refused
// until it exits. A restart holds the host before it stops it, so no message gets in between the check and the stop.
// It takes stdinMu, as a send does, so a send that is being written is seen as the turn it opens.
func (h *host) hold() (idle bool) {
	h.stdinMu.Lock()
	defer h.stdinMu.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.busyLocked() {
		return false
	}
	h.holding = true
	return true
}

// planStop records that the app is about to stop the host for reason, with the text its exit logs: chat.ByOwner or
// none for a settle, the access a restart starts with.
func (h *host) planStop(reason, text string) error {
	switch {
	case reason != chat.StopSettle && reason != chat.StopRestart:
		return fmt.Errorf("a stop's reason is %s or %s, not %q", chat.StopSettle, chat.StopRestart, reason)
	case reason == chat.StopSettle && text != "" && text != chat.ByOwner:
		return fmt.Errorf("a settle's text is %s or none, not %q", chat.ByOwner, text)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.plannedStop, h.stopText = reason, text
	return nil
}

// release ends a hold and forgets a planned stop.
func (h *host) release() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.holding, h.plannedStop, h.stopText = false, "", ""
}

// busyLocked needs h.mu. A task Claude runs in the background keeps the host busy as a turn does, but a shell does not.
func (h *host) busyLocked() bool {
	return h.turnOpen || len(h.approvals) > 0 || len(h.queued) > 0 || h.rewinding || h.tasks.Working() > 0
}

// setMode asks Claude to change its permission mode, plan or default, and logs the mode once Claude takes it. A change
// to or from bypassPermissions is a restart, never this op. It is refused while the host is busy: a turn keeps the mode
// it started with. The request is written under stdinMu, as a send is, so no message gets in between the check and the
// write.
func (h *host) setMode(mode string) error {
	if mode != "plan" && mode != "default" {
		return fmt.Errorf("the mode op takes plan or default, not %q", mode)
	}
	if h.planOnly && mode != "plan" {
		return errPlanOnly
	}
	id := h.nextID()
	got := make(chan chat.Event, 1)
	h.stdinMu.Lock()
	h.mu.Lock()
	if h.exited {
		h.mu.Unlock()
		h.stdinMu.Unlock()
		return errExited
	}
	if h.holding {
		h.mu.Unlock()
		h.stdinMu.Unlock()
		return errRestarting
	}
	if h.busyLocked() {
		err := errModeDuringTurn
		if !h.turnOpen && len(h.approvals) == 0 && len(h.queued) == 0 {
			err = errModeWhileSubagents
		}
		h.mu.Unlock()
		h.stdinMu.Unlock()
		return err
	}
	h.replies[id] = got
	was := h.mode
	h.mu.Unlock()
	err := h.writeLocked(claude.SetPermissionMode(id, mode))
	h.stdinMu.Unlock()
	if err != nil {
		h.dropReply(id)
		return err
	}
	r, ok := h.await(id, got)
	if !ok {
		return errors.New("Claude did not answer the mode change")
	}
	if r.Error {
		return errors.New(cmp.Or(r.Text, "Claude did not change its mode"))
	}
	h.noteAccess(was, mode)
	h.modeIs(mode)
	return nil
}

// noteAccess keeps the text that the next message tells Claude of its new mode: the Read text for plan, and that plan
// mode is off for default. A mode that does not change leaves the note as it is; a later switch replaces an unsent one.
func (h *host) noteAccess(was, mode string) {
	if mode == was {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.accessNote = prompts.Write()
	if mode == "plan" {
		h.accessNote = prompts.Read()
	}
}

// applyFlags asks Claude to merge settings into the ones it runs with. Claude takes them in at once and uses them from
// its next turn, so a turn that runs is no reason to wait. It prefixes its reasons with the request's name.
func (h *host) applyFlags(settings map[string]any) error {
	if len(settings) == 0 {
		return errors.New("the flags op needs settings")
	}
	h.mu.Lock()
	holding := h.holding
	h.mu.Unlock()
	if holding {
		return errRestarting
	}
	r, err := h.ask(func(id string) []byte { return claude.ApplyFlagSettings(id, settings) }, nil)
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

// await waits up to the request timeout for Claude's reply to the request id, and stops waiting for it after that.
func (h *host) await(id string, got <-chan chat.Event) (chat.Event, bool) {
	select {
	case r := <-got:
		return r, true
	case <-time.After(h.requestTimeout):
		h.dropReply(id)
		return chat.Event{}, false
	}
}

// ask writes the control request that line makes for a new request id and waits for Claude's reply to it. A reply that
// says Claude does not know the request is errUnsupported. With late set, a reply that does not come in time is still
// awaited: late gets it, or the error Claude's exit answers with, and ask returns errAnswerLate.
func (h *host) ask(line func(id string) []byte, late func(chat.Event)) (chat.Event, error) {
	id := h.nextID()
	got := make(chan chat.Event, 1)
	h.mu.Lock()
	if h.exited {
		h.mu.Unlock()
		return chat.Event{}, errExited
	}
	h.replies[id] = got
	h.mu.Unlock()
	if err := h.write(line(id)); err != nil {
		h.dropReply(id)
		return chat.Event{}, err
	}
	if late != nil {
		select {
		case r := <-got:
			return known(r)
		case <-time.After(h.requestTimeout):
			go func() { late(<-got) }()
			return chat.Event{}, errAnswerLate
		}
	}
	r, ok := h.await(id, got)
	if !ok {
		return chat.Event{}, errNoAnswer
	}
	return known(r)
}

// known is Claude's reply r, or errUnsupported when it says Claude does not know the request.
func known(r chat.Event) (chat.Event, error) {
	switch {
	case r.Error && UnknownRequest(r.Text):
		return chat.Event{}, errUnsupported
	}
	return r, nil
}

// UnknownRequest says whether Claude's error text for a control request says it does not know the request.
func UnknownRequest(text string) bool {
	return slices.ContainsFunc(unsupportedWords, func(w string) bool { return strings.Contains(text, w) })
}

// usage asks Claude for the plan's usage and limits and returns its answer. It holds no lock while it waits, so a turn,
// a send or an approval goes on meanwhile, and nothing of it is logged.
func (h *host) usage() (json.RawMessage, error) {
	r, err := h.ask(claude.GetUsage, nil)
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

// rewindableLocked says why the host cannot rewind to before the user message id now, nil when it can. It needs h.mu.
func (h *host) rewindableLocked(id string) error {
	switch {
	case h.exited:
		return errExited
	case h.holding:
		return errRestarting
	case h.rewinding:
		return errRewinding
	case h.busyLocked():
		return errEditDuringTurn
	case !slices.Contains(h.prompts, id):
		return errNotInConversation
	}
	return nil
}

// previewRewind says what a rewind of the files to before the user message id would change, and changes nothing. That
// the files cannot be rewound, as Claude says or because one is outside within, is the answer's reason, not an error:
// the conversation may still rewind.
func (h *host) previewRewind(id, within string) (FileChanges, error) {
	h.mu.Lock()
	err := h.rewindableLocked(id)
	h.mu.Unlock()
	if err != nil {
		return FileChanges{}, err
	}
	changes, err := h.rewindFiles(id, true)
	if refused := (*filesRefusal)(nil); errors.As(err, &refused) {
		return FileChanges{Files: []string{}, Reason: refused.Error()}, nil
	}
	if err == nil && within != "" {
		if out := outside(changes.Files, within); out != "" {
			changes.Reason = errOutside(out, within).Error()
		}
	}
	return changes, err
}

// rewind takes Claude's conversation back to before the user message id, logs a rewind event and returns the message's
// text. With within set it first puts back the files Claude's turns edited since, once a dry run shows that every one
// is inside within. While it runs the host takes no message, so the newest message it names to Claude stays the newest.
// The rewind is logged only once Claude says the conversation rewound.
//
// A conversation rewind Claude does not answer in time keeps the host rewinding until Claude answers or exits, and is
// logged when Claude says it rewound then.
func (h *host) rewind(id, within string) (string, error) {
	h.stdinMu.Lock()
	h.mu.Lock()
	err := h.rewindableLocked(id)
	latest := ""
	if err == nil {
		h.rewinding, latest = true, h.prompts[len(h.prompts)-1]
	}
	h.mu.Unlock()
	h.stdinMu.Unlock()
	if err != nil {
		return "", err
	}
	waiting := false
	defer func() {
		if !waiting {
			h.rewound()
		}
	}()
	if within != "" {
		changes, err := h.rewindFiles(id, true)
		if err != nil {
			return "", err
		}
		if out := outside(changes.Files, within); out != "" {
			return "", errOutside(out, within)
		}
		if _, err := h.rewindFiles(id, false); errors.Is(err, errNoAnswer) {
			return "", errFilesUnknown
		} else if err != nil {
			return "", err
		}
	}
	prefill, err := h.rewindConversation(id, latest, func(prefill string, err error) {
		if err == nil {
			h.logRewind(id)
		}
		h.rewound()
	})
	waiting = errors.Is(err, errAnswerLate)
	switch {
	case err != nil && within != "" && waiting:
		return "", fmt.Errorf("The files were put back. %w", err)
	case err != nil && within != "":
		return "", fmt.Errorf("The files were put back, but the conversation was not: %w", err)
	case err != nil:
		return "", err
	}
	if err := h.logRewind(id); err != nil {
		return "", err
	}
	return prefill, nil
}

// logRewind logs that Claude's conversation went back to before the user message id.
func (h *host) logRewind(id string) error {
	_, err := h.publish(chat.Event{Kind: chat.KindRewind, ID: id})
	if err != nil {
		fmt.Fprintf(h.echo, "host: logging the rewind to %s: %v\n", id, err)
	}
	return err
}

// rewound ends the rewind: the host takes messages again.
func (h *host) rewound() {
	h.mu.Lock()
	h.rewinding = false
	h.mu.Unlock()
}

func errOutside(file, dir string) error {
	return fmt.Errorf("The rewind would change %s, which is outside %s, so no file was changed", file, dir)
}

// rewindFiles asks Claude to put back the files its turns edited since before the user message id, or with dryRun only
// to say what that would change.
func (h *host) rewindFiles(id string, dryRun bool) (FileChanges, error) {
	r, err := h.ask(func(req string) []byte { return claude.RewindFiles(req, id, dryRun) }, nil)
	if err != nil {
		return FileChanges{}, err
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
		return FileChanges{}, filesRefused(cmp.Or(r.Text, a.Error))
	}
	if a.FilesChanged == nil {
		a.FilesChanged = []string{}
	}
	return FileChanges{Files: a.FilesChanged, Insertions: a.Insertions, Deletions: a.Deletions}, nil
}

// filesRefusal is Claude saying it cannot rewind the files, in words for the owner.
type filesRefusal struct{ reason string }

func (r *filesRefusal) Error() string { return r.reason }

// filesRefused is why Claude did not rewind the files. Claude keeps no checkpoint for a thread started without them,
// nor for a message sent before they were on.
func filesRefused(reason string) error {
	if strings.Contains(reason, "File rewinding is not enabled") || strings.Contains(reason, "No file checkpoint found") {
		return &filesRefusal{errNoCheckpoints.Error()}
	}
	return &filesRefusal{cmp.Or(reason, "Claude did not rewind the files")}
}

// rewindConversation asks Claude to take its conversation back to before the user message id, naming latest as the
// newest message the host knows of, and returns the message's text. When Claude does not answer in time it returns
// errAnswerLate, and late gets what Claude answers later.
func (h *host) rewindConversation(id, latest string, late func(prefill string, err error)) (string, error) {
	r, err := h.ask(func(req string) []byte { return claude.RewindConversation(req, id, latest) }, func(r chat.Event) {
		late(h.conversationRewound(r))
	})
	if err != nil {
		return "", err
	}
	return h.conversationRewound(r)
}

// conversationRewound is the message's text when Claude's reply r says the conversation rewound, else why it did not.
func (h *host) conversationRewound(r chat.Event) (string, error) {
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
		return "", errEditDuringTurn
	case "target_not_found":
		return "", errNotInConversation
	}
	return "", errors.New(cmp.Or(a.Error, "Claude did not rewind the conversation"))
}

// outside is the first of files that is not inside dir, "" when every one is. A rewind may bring back a file that is
// gone, so the check holds for paths that do not exist.
func outside(files []string, dir string) string {
	for _, f := range files {
		if !filepath.IsAbs(f) || !folder.Inside(f, dir) {
			return f
		}
	}
	return ""
}

// replied hands Claude's reply to the control request that waits on it; a reply nothing waits on is dropped.
func (h *host) replied(e chat.Event) {
	h.mu.Lock()
	ch, ok := h.replies[e.ID]
	delete(h.replies, e.ID)
	h.mu.Unlock()
	if ok {
		ch <- e
	}
}

func (h *host) dropReply(id string) {
	h.mu.Lock()
	delete(h.replies, id)
	h.mu.Unlock()
}

// modeIs logs Claude's permission mode when it is not the one the log holds last. Claude reports the change the host
// asked for as well as its own, so the one the host logs on Claude's reply is not logged twice.
func (h *host) modeIs(mode string) {
	h.mu.Lock()
	if mode == h.mode {
		h.mu.Unlock()
		return
	}
	e, err := h.appendLocked(chat.Event{Kind: chat.KindMode, Text: mode})
	if err == nil {
		h.mode = mode
	}
	h.mu.Unlock()
	if err != nil {
		fmt.Fprintf(h.echo, "host: %v\n", err)
		return
	}
	h.echoEvent(e)
}

// answer takes the approval and logs the answer in one step under h.mu, so a turn that ends meanwhile cannot leave a stale answer to write, and a failed log keeps the approval open. An allow with input sends it in place of the tool's own and logs it, so the chat can show a question's answers.
func (h *host) answer(id string, allow bool, message string, given json.RawMessage) error {
	if len(given) > 0 && !isObject(given) {
		return errors.New("an answer's input must be a JSON object")
	}
	h.stdinMu.Lock()
	defer h.stdinMu.Unlock()
	h.mu.Lock()
	if h.exited {
		h.mu.Unlock()
		return errExited
	}
	if h.holding {
		h.mu.Unlock()
		return errRestarting
	}
	i := h.approvalIndex(id)
	if i < 0 {
		h.mu.Unlock()
		return fmt.Errorf("no approval %q is waiting", id)
	}
	input := h.approvals[i].Input
	if len(given) > 0 {
		input = given
	}
	// claude.Allow panics on input that is not JSON, and a panic here would end the thread's Claude.
	if allow && len(input) > 0 && !json.Valid(input) {
		h.mu.Unlock()
		return fmt.Errorf("approval %q has input that is not JSON", id)
	}
	answer := chat.Event{Kind: chat.KindAnswer, ID: id, Text: "deny"}
	line := claude.Deny(id, message)
	if allow {
		answer.Text, answer.Input = "allow", given
		line = claude.Allow(id, input)
	}
	e, err := h.appendLocked(answer)
	if err != nil {
		h.mu.Unlock()
		return err
	}
	h.mu.Unlock()
	h.echoEvent(e)
	return h.writeLocked(line)
}

// approvalIndex must be called with h.mu held; it is -1 when no approval id waits.
func (h *host) approvalIndex(id string) int {
	for i, a := range h.approvals {
		if a.ID == id {
			return i
		}
	}
	return -1
}

func isObject(raw json.RawMessage) bool {
	var m map[string]json.RawMessage
	return json.Unmarshal(raw, &m) == nil && m != nil
}

// readImages reads each file as an image block's data, refusing one that is too big or not a picture Claude takes.
func readImages(files []string) ([]claude.Image, error) {
	images := make([]claude.Image, 0, len(files))
	for _, path := range files {
		data, err := readLimited(path, MaxImage)
		if err != nil {
			return nil, err
		}
		mime := http.DetectContentType(data)
		if !imageTypes[mime] {
			return nil, fmt.Errorf("%s is not a PNG, JPEG, GIF or WebP image", path)
		}
		images = append(images, claude.Image{Mime: mime, Data: base64.StdEncoding.EncodeToString(data)})
	}
	return images, nil
}

func readLimited(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s is over %.2f MB", path, float64(limit)/(1<<20))
	}
	return data, nil
}

// newMessageID is a random UUID v4, the uuid Claude echoes back when it takes the message in.
func newMessageID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// subscribe sends the logged events after `after`, then live events, until the client hangs up, falls too far behind or the host stops.
func (h *host) subscribe(conn net.Conn, after int64) {
	s, err := h.addSubscriber(conn)
	if err != nil {
		writeReply(conn, "", err)
		return
	}
	defer h.removeSubscriber(s)
	logged, err := chat.ReadLog(h.logPath, after)
	if err != nil {
		writeReply(conn, "", err)
		return
	}
	if writeReply(conn, "", nil) != nil {
		return
	}
	enc := json.NewEncoder(conn)
	for _, e := range logged {
		if e.Seq > s.mark {
			break
		}
		if enc.Encode(e) != nil {
			return
		}
	}
	gone := make(chan struct{})
	go func() {
		io.Copy(io.Discard, conn)
		close(gone)
	}()
	for {
		select {
		case e, ok := <-s.ch:
			if !ok {
				return
			}
			if e.Persisted() && e.Seq <= after {
				continue
			}
			if enc.Encode(e) != nil {
				return
			}
		case <-gone:
			return
		}
	}
}

func (h *host) addSubscriber(conn net.Conn) (*subscriber, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, errors.New("host is stopping")
	}
	s := &subscriber{ch: make(chan chat.Event, subscriberBuffer), conn: conn, mark: h.log.Last()}
	h.subs[s] = struct{}{}
	return s, nil
}

func (h *host) removeSubscriber(s *subscriber) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.subs, s)
}

func writeReply(conn net.Conn, id string, err error) error {
	return writeAnswer(conn, reply{ID: id}, err)
}

// writeAnswer writes rep, or in its place a refusal with err, which says so when Claude did not know a request.
func writeAnswer(conn net.Conn, rep reply, err error) error {
	if err != nil {
		rep = reply{Error: err.Error(), Unsupported: errors.Is(err, errUnsupported) || errors.Is(err, errNoUsage), Approval: errors.Is(err, errApprovalWaits), Restarting: errors.Is(err, errRestarting)}
	}
	rep.OK = err == nil
	return writeJSON(conn, rep)
}

func writeJSON(conn net.Conn, r reply) error {
	b, _ := json.Marshal(r)
	_, err := conn.Write(append(b, '\n'))
	return err
}

func listen(path string) (net.Listener, error) {
	if len(path) > MaxSocketPath {
		return nil, fmt.Errorf("socket path %s is %d bytes, over the %d a unix socket allows", path, len(path), MaxSocketPath)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := checkPrivateDir(dir); err != nil {
		return nil, err
	}
	if err := removeStale(path); err != nil {
		return nil, err
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		ln.Close()
		return nil, err
	}
	return ln, nil
}

// checkPrivateDir refuses a socket folder another user could reach: the socket is open to anyone in the folder until it is made 0600.
func checkPrivateDir(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if info.Mode().Perm() != 0o700 {
		return fmt.Errorf("socket folder %s has mode %o, want 700", dir, info.Mode().Perm())
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return fmt.Errorf("socket folder %s is owned by another user", dir)
	}
	return nil
}

// removeStale removes a socket file left by a host that died, and refuses one a live host still listens on.
func removeStale(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("%s exists and is not a socket", path)
	}
	conn, err := net.DialTimeout("unix", path, time.Second)
	if err == nil {
		conn.Close()
		return fmt.Errorf("a host already listens on %s", path)
	}
	if !errors.Is(err, syscall.ECONNREFUSED) {
		return fmt.Errorf("check socket %s: %w", path, err)
	}
	return os.Remove(path)
}

func echoLine(e chat.Event) string {
	var s string
	switch e.Kind {
	case chat.KindInit:
		s = "session " + e.ID
	case chat.KindUser:
		s = "you: " + e.Text
	case chat.KindMessage:
		s = "claude: " + e.Text
	case chat.KindThought:
		first, _, _ := strings.Cut(strings.TrimSpace(e.Text), "\n")
		s = "thinking: " + first
	case chat.KindToolUse:
		s = "tool: " + e.Tool + " " + string(e.Input)
	case chat.KindToolResult:
		s = "result: " + e.Text
		if e.Error {
			s = "tool error: " + e.Text
		}
	case chat.KindApproval:
		s = "asks to use " + e.Tool + " " + string(e.Input)
	case chat.KindAnswer:
		s = "answer: " + e.Text
	case chat.KindTurnEnd:
		s = "turn ended"
		if e.Cost > 0 {
			s += fmt.Sprintf(", $%.4f", e.Cost)
		}
		if e.Error {
			s += ", with an error"
		}
	case chat.KindDraft:
		s = "draft: " + e.Text
	case chat.KindQueued:
		s = "queued: " + e.Text
	case chat.KindUnsent:
		s = "not sent: " + e.Text
	case chat.KindInterrupt:
		s = "interrupted"
	case chat.KindCompact:
		s = "compacted"
	case chat.KindMode:
		s = "permission mode: " + e.Text
	case chat.KindTaskStart:
		s = "task started: " + e.Text
	case chat.KindTaskEnd:
		s = "task ended: " + e.Text
		switch {
		case e.Stop == chat.TaskStopped:
			s = "task stopped: " + e.Text
		case e.Error:
			s = "task failed: " + e.Text
		}
	case chat.KindExit:
		s = "claude exited"
		switch {
		case e.Stop == chat.StopRestart:
			s = "claude stopped for a restart with access " + e.Text
		case e.Stop == chat.StopSettle:
			s = "claude stopped: the thread settled"
		case e.Text != "":
			s += ": " + e.Text
		}
	default:
		s = string(e.Kind)
	}
	if e.Agent != "" {
		s = "subagent: " + s
	}
	return clip(strings.Join(strings.Fields(s), " "), echoWidth)
}

func clip(s string, runes int) string {
	n := 0
	for i := range s {
		if n == runes {
			return s[:i] + "…"
		}
		n++
	}
	return s
}

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}
