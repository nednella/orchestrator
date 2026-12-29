// Package host runs one thread's agent headless, keeps its chat log and serves a unix socket the app and the orchestrator command talk to.
package host

import (
	"bufio"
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
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/folder"
	"github.com/nednella/orchestrator/internal/mcp"
	"github.com/nednella/orchestrator/internal/prompts"
	"github.com/nednella/orchestrator/internal/thread"
)

type Config struct {
	Log, Socket, Dir string
	// Agent is what the host runs, started with Argv.
	Agent     agent.Connector
	Argv, Env []string
	Echo      io.Writer
	// Interrupts interrupts the agent's turn at each signal, as the socket's interrupt op does.
	Interrupts <-chan os.Signal
	// RequestTimeout is how long the host waits for the agent's reply to a request, and for a client's request to be
	// written, and StopGrace how long the agent has to exit after SIGTERM before it gets SIGKILL. Zero is the default of
	// 10 and 5 seconds; a test shortens them.
	RequestTimeout, StopGrace time.Duration
	// PlanOnly keeps the agent in plan mode, as an orchestrator runs: its asks to leave it and any mode op but plan are
	// refused.
	PlanOnly bool
	// Launch is agent.Start's.
	Launch agent.Launch
	// Fresh says the run begins a new conversation in a thread that changed its agent, and Model is the model the owner
	// changed the thread to with this run, "" for none. The run's start logs both.
	Fresh bool
	Model string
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
// the app. A thread's message, framed for the agent, logs its bare words as body, and result marks a child's result.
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

// unsent is the event that says the message id never reached the agent, with the words the chat shows of it.
func (m message) unsent(id string) chat.Event {
	return chat.Event{Kind: chat.KindUnsent, ID: id, Text: m.text, From: m.from, Body: m.body, Result: m.result}
}

type subscriber struct {
	ch   chan chat.Event
	conn net.Conn
	// mark is the newest Seq in the log when the subscriber was added: the replay sends up to it, ch carries the rest.
	mark int64
}

type host struct {
	requestTimeout time.Duration

	// agent is what runs, and conn its run.
	agent agent.Connector
	conn  agent.Connection

	logPath string
	log     *chat.Log
	echo    io.Writer

	echoMu           sync.Mutex
	echoConversation string  // the thread id the echo showed last
	echoTotal        float64 // the agent's running cost at the last turn's end

	// inputMu keeps the log and the agent's input in one order: it is held from the check of an input over its log to its
	// write. The lock order is inputMu, then mu, and conn is never called with mu held.
	inputMu sync.Mutex
	// unreached are the messages written before the agent answered, which an agent that fails then never read.
	unreached []chat.Event

	handlers sync.WaitGroup

	mu        sync.Mutex
	closed    bool
	exited    bool
	subs      map[*subscriber]struct{}
	conns     map[net.Conn]struct{}
	approvals []chat.Event // in the order the agent asked, as chat.Waiting keeps them
	// subagentCalls are the calls of subagents that have no result yet, each to the Agent call of its subagent: an
	// approval names the subagent that asks by its task id, which only a task in the background has, so a subagent
	// the agent waits on is found by the call.
	subagentCalls map[string]string
	// turnOpen is set from writing a user line, from the agent taking in a queued one, or from the agent starting a turn of
	// its own, until the turn ends.
	turnOpen bool
	// stopped is set from an interrupt of the open turn until the turn ends.
	stopped bool
	// tasks are what the agent runs in the background, beside its turns and after them.
	tasks chat.Tasks
	// queued holds the messages written during a turn that the agent has not taken in yet. The agent runs one written during
	// a turn's last step as a turn of its own after that turn ends, so the host stays busy while any is left.
	queued map[string]message
	// mode is the permission mode the log holds last, "" until the agent reports one.
	mode string
	// accessNote is what the agent must learn of the access the owner switched to; its next message carries it, since the
	// system prompt it started with cannot change. It is not logged.
	accessNote string
	// holding is set once the host answered a hold as idle, before a restart: it takes no more input.
	holding bool
	// plannedStop is why the app said it stops the host, chat.StopSettle or chat.StopRestart, "" until it says so; the
	// exit is then logged as that stop, with stopText as its Text, and not as an error.
	plannedStop, stopText string
	// conversation is what the agent's conversation holds, as the log says, and before what the conversations of the
	// thread's agents before a change held.
	conversation, before chat.Conversation
	// history is the thread's chat before the agent's conversation began, "" for an agent that was there from the
	// start, and historyLeft how many entries it leaves out. The first message of the conversation carries it, which is
	// not logged.
	history     string
	historyLeft int
	// rewinding is set while a rewind runs: the host then takes no message and no mode change.
	rewinding bool
	// planOnly keeps the agent in plan mode: Config.PlanOnly.
	planOnly bool
}

// Run starts the agent and serves the socket until the agent exits, then returns the agent's exit error. Cancelling ctx stops the agent and the processes it started: SIGTERM, then SIGKILL after 5 s.
func Run(ctx context.Context, c Config) error {
	if len(c.Argv) == 0 {
		return errors.New("host: no command to run")
	}
	log, err := chat.OpenLog(c.Log)
	if err != nil {
		return err
	}
	// The run's start is logged before anyone can connect, so a reader that reached the socket finds it in the log.
	if _, err := log.Append(chat.Event{Kind: chat.KindStart, Provider: c.Agent.Name(), ProviderLabel: c.Agent.Label(), Fresh: c.Fresh, Model: c.Model}); err != nil {
		log.Close()
		return err
	}
	logged, err := chat.ReadLog(c.Log, 0, append([]chat.Kind{chat.KindStart}, chat.ConversationKinds...)...)
	if err != nil {
		log.Close()
		return err
	}
	began := chat.Began(logged, c.Agent.Name())
	var conversation, before chat.Conversation
	for _, e := range logged[:began] {
		before.See(e)
	}
	for _, e := range logged[began:] {
		conversation.See(e)
	}
	history, left, err := historyBefore(c.Log, logged[began])
	if err != nil {
		log.Close()
		return err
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
		agent:          c.Agent,
		logPath:        c.Log,
		log:            log,
		echo:           &lockedWriter{w: echo},
		subs:           map[*subscriber]struct{}{},
		conns:          map[net.Conn]struct{}{},
		queued:         map[string]message{},
		conversation:   conversation,
		before:         before,
		history:        history,
		historyLeft:    left,
		planOnly:       c.PlanOnly,

		subagentCalls: map[string]string{},
	}
	if c.Launch.Resume != "" && c.Agent.Capabilities().KeepsPrompt {
		h.noteUntold(chat.ModeOf(c.Launch.Access))
	}
	defer h.shutdown(ln)

	h.conn, err = c.Agent.Connect(ctx, agent.Start{
		Dir: c.Dir, Argv: c.Argv, Env: c.Env, Echo: h.echo, StopGrace: cmp.Or(c.StopGrace, stopGrace), PlanOnly: c.PlanOnly, Launch: c.Launch,
	}, h)
	if err != nil {
		h.publishExit(err)
		return err
	}
	h.handlers.Add(1)
	go h.serve(ln)
	done := make(chan struct{})
	go h.interruptOn(c.Interrupts, done)
	err = h.conn.Wait()
	close(done)
	if !h.conn.Answered() {
		h.notReached()
	}
	h.mu.Lock()
	h.exited = true
	h.mu.Unlock()
	h.publishExit(err)
	return err
}

// historyBefore is the chat in the log at path before the start began, for an agent that was not there: "" when that is no
// change of the agent.
func historyBefore(path string, began chat.Event) (text string, left int, err error) {
	if !began.Fresh {
		return "", 0, nil
	}
	events, err := chat.ReadLog(path, 0, chat.HistoryKinds...)
	if err != nil {
		return "", 0, err
	}
	text, left = chat.History(slices.DeleteFunc(events, func(e chat.Event) bool { return e.Seq >= began.Seq }), chat.HistoryMost)
	return text, left, nil
}

// notReached tells that the messages sent before the agent answered did not reach it: it has ended without an answer.
func (h *host) notReached() {
	h.inputMu.Lock()
	unreached := h.unreached
	h.inputMu.Unlock()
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

// errExited refuses an op once the agent has exited.
func (h *host) errExited() error { return fmt.Errorf("%s has exited", h.agent.Name()) }

// publishExit logs the agent's exit. One the app said it would make is that stop and no error, though the agent exits on the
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

// stopTasks logs the end of each task the agent left running when it exited: they ended with it.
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

// Event logs what the agent did and hands it on, but for its asks to run an orchestrator tool the host allows itself.
func (h *host) Event(e chat.Event) {
	switch {
	case e.Kind == chat.KindMode:
		h.modeIs(e.Text)
		return
	case e.Kind == chat.KindStart:
		e.Provider, e.ProviderLabel = h.agent.Name(), h.agent.Label()
	case e.Kind == chat.KindApproval && h.allowsOrchestratorTool(e.Tool):
		h.allowOrchestratorTool(e)
		return
	case e.Kind == chat.KindTaskEnd && !h.agent.Capabilities().ReportsTasks:
		h.taskEndedQuietly(e)
		return
	}
	if _, err := h.publish(e); err != nil {
		fmt.Fprintf(h.echo, "host: %v\n", err)
	}
}

// taskEndedQuietly logs the end e of a task of an agent that starts no turn to tell of it. The last subagent to end while
// no turn runs ends the thread's work, which a turn_end says, as the one of the agent's own turn does for the others.
func (h *host) taskEndedQuietly(e chat.Event) {
	e.Quiet = true
	var logged []chat.Event
	h.mu.Lock()
	worked := h.tasks.Working() > 0
	e, err := h.appendLocked(e)
	if err == nil {
		logged = append(logged, e)
		if worked && h.tasks.Working() == 0 && !h.turnOpen && len(h.queued) == 0 {
			if e, err = h.appendLocked(chat.Event{Kind: chat.KindTurnEnd, Quiet: true}); err == nil {
				logged = append(logged, e)
			}
		}
	}
	h.mu.Unlock()
	for _, e := range logged {
		h.echoEvent(e)
	}
	if err != nil {
		fmt.Fprintf(h.echo, "host: %v\n", err)
	}
}

// Ended refuses every op from here on: the agent writes no more.
func (h *host) Ended() {
	h.mu.Lock()
	h.exited = true
	h.mu.Unlock()
}

// allowsOrchestratorTool says whether the host answers the agent's ask to run tool itself: in plan mode the agent asks for a tool
// that changes things even when it is allowed. Every thread runs the orchestrator tools a Read thread may; the ones only a
// thread that writes may run, it runs once the agent reports a mode other than plan, so a Read thread asks the owner for
// them. Only the tools orchestrator serves are answered so, never another tool of a server that is also named orchestrator.
func (h *host) allowsOrchestratorTool(tool string) bool {
	name := h.agent.OrchestratorTool(tool)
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

// allowOrchestratorTool answers the agent's ask to run an orchestrator tool with yes, and logs nothing.
func (h *host) allowOrchestratorTool(e chat.Event) {
	h.handlers.Go(func() {
		if err := h.conn.Allow(e.ID, e.Input); err != nil {
			fmt.Fprintf(h.echo, "host: allowing %s: %v\n", e.Tool, err)
		}
	})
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

// appendLocked must be called with h.mu held. Logging and fan-out both happen under h.mu, so a subscriber added in between sees e in the log or on its channel, never both and never neither. Once the agent has ended its output, only the exit event is taken.
func (h *host) appendLocked(e chat.Event) (chat.Event, error) {
	if h.exited && e.Kind != chat.KindExit {
		return chat.Event{}, h.errExited()
	}
	return h.logLocked(e)
}

// logLocked logs e and hands it on, as appendLocked does, whether or not the agent has exited.
func (h *host) logLocked(e chat.Event) (chat.Event, error) {
	named := h.tasks.Named(e)
	if call, ok := h.subagentCalls[e.Parent]; ok && e.Kind == chat.KindApproval && named.Agent == e.Agent {
		named.Agent = call
	}
	e, err := h.log.Append(named)
	if err != nil {
		return chat.Event{}, err
	}
	h.conversation.See(e)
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
		h.turnOpen, h.stopped = false, false
	case chat.KindInterrupt:
		h.stopped = h.turnOpen
	case chat.KindExit:
		h.exited = true
		clear(h.subagentCalls)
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

// startsTurn reports whether the agent's own output of kind comes only in a turn: one the agent starts of its own, to tell of
// a task's end, opens with it.
func startsTurn(kind chat.Kind) bool {
	switch kind {
	case chat.KindDelta, chat.KindThinking, chat.KindThought, chat.KindMessage, chat.KindToolUse:
		return true
	}
	return false
}

// echoEvent shows e in the pane. The agent sends its session id at every turn and its running cost at every turn's end,
// so the echo shows the id only when it changes and the cost as the turn's own; a total below the last starts a new
// count, and a result with no cost shows none and keeps the count.
func (h *host) echoEvent(e chat.Event) {
	if !e.Persisted() || e.Kind == chat.KindCommands || e.Kind == chat.KindUsage {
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
	fmt.Fprintln(h.echo, echoLine(h.agent.Name(), e))
}

// interruptOn interrupts the agent's turn at each signal until done closes.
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

// send gives the message to the agent and returns its id.
// While an approval waits, the owner's message denies each waiting tool with the text, and the paths of its images, as
// the reason and is not written as a message, and a thread's is refused: only the owner answers an approval. While a turn runs, it is logged as queued
// and written at once: the agent takes it in at the turn's next step, or runs it as its own turn after this one, and its
// echo then logs it as the user's. Logging and writing happen under inputMu, so the log and the agent hold messages in
// the same order.
func (h *host) send(m message) (string, error) {
	images, err := readImages(m.files)
	if err != nil {
		return "", err
	}
	id := newMessageID()
	h.inputMu.Lock()
	defer h.inputMu.Unlock()
	if err := h.conn.Err(); err != nil {
		return "", err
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
	writes, logged, err := h.sendLocked(id, m, images)
	h.mu.Unlock()
	for _, e := range logged {
		h.echoEvent(e)
	}
	for _, write := range writes {
		if werr := write(); werr != nil {
			return "", werr
		}
	}
	if err != nil {
		return "", err
	}
	if !h.conn.Answered() {
		h.unreached = append(h.unreached, m.unsent(id))
	}
	return id, nil
}

// sendLocked must be called with inputMu and h.mu held. It logs the message and returns the writes to the agent for what
// it logged, also when it fails partway.
func (h *host) sendLocked(id string, m message, images []agent.Image) (writes []func() error, logged []chat.Event, err error) {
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
		// turn of the thread's own agent.
		parent, subagent := h.approvals[0].ID, h.approvals[0].Agent
		for len(h.approvals) > 0 {
			a := h.approvals[0]
			if a.Agent == "" {
				subagent = ""
			}
			if err := log(chat.Event{Kind: chat.KindAnswer, ID: a.ID, Text: "deny"}); err != nil {
				return writes, logged, err
			}
			writes = append(writes, func() error { return h.conn.Deny(a.ID, prompts.Denied(m.text, m.files)) })
		}
		return writes, logged, log(chat.Event{Kind: chat.KindUser, ID: id, Text: m.text, Files: m.files, Parent: parent, Agent: subagent})
	}
	text := m.text
	if h.accessNote != "" {
		text = prompts.AccessChange(h.accessNote, text)
		h.accessNote = ""
	}
	if h.history != "" && len(h.conversation.Prompts) == 0 && len(h.queued) == 0 {
		text = prompts.EarlierChat(rand.Text(), h.history, h.historyLeft, text)
	}
	write := func() error { return h.conn.Send(agent.Message{ID: id, Text: text, Images: images}) }
	if h.turnOpen || len(h.queued) > 0 {
		if err := log(m.event(chat.KindQueued, id)); err != nil {
			return nil, logged, err
		}
		h.queued[id] = m
		return []func() error{write}, logged, nil
	}
	if err := log(m.event(chat.KindUser, id)); err != nil {
		return nil, logged, err
	}
	h.turnOpen = true
	return []func() error{write}, logged, nil
}

// Taken handles the agent taking in the user message id. A queued one is logged as the user's now, and its turn is open:
// the agent may run it as a turn of its own after the turn it was written during.
func (h *host) Taken(id string) { h.take(id, false) }

func (h *host) Joins(id string) bool { return h.take(id, true) }

// take reports false for a queued message that joins a turn which was stopped, and leaves it queued.
func (h *host) take(id string, joins bool) bool {
	h.mu.Lock()
	m, ok := h.queued[id]
	if !ok || joins && h.stopped {
		h.mu.Unlock()
		return !ok
	}
	delete(h.queued, id)
	h.turnOpen = true
	e, err := h.appendLocked(m.event(chat.KindUser, id))
	h.mu.Unlock()
	if err != nil {
		fmt.Fprintf(h.echo, "host: %v\n", err)
		return true
	}
	h.echoEvent(e)
	return true
}

// interrupt logs an interrupt and writes it; from is the thread that asked for it, "" for the owner. With queued set,
// it is Send now for that queued message: the agent answers the interrupt with the messages it still holds and runs them
// next, so the message is not written again.
func (h *host) interrupt(queued, from string) error {
	h.inputMu.Lock()
	defer h.inputMu.Unlock()
	if err := h.conn.Err(); err != nil {
		return err
	}
	h.mu.Lock()
	if _, ok := h.queued[queued]; queued != "" && !ok {
		h.mu.Unlock()
		return fmt.Errorf("no queued message %s", queued)
	}
	// With the turn over, the agent runs the queued messages by itself, and an interrupt would stop that turn before it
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
	waiting := slices.Collect(maps.Keys(h.queued))
	h.mu.Unlock()
	h.echoEvent(e)
	return h.conn.Interrupt(waiting)
}

// Dropped logs unsent each queued message that the agent no longer holds after an interrupt.
func (h *host) Dropped(ids []string) {
	h.mu.Lock()
	var unsent []chat.Event
	for _, id := range ids {
		m, ok := h.queued[id]
		if !ok {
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
	errApprovalWaits      = errors.New("This thread waits on an approval")
)

// hold says whether the host is idle and, when it is, holds it: every later send, answer and mode change is refused
// until it exits. A restart holds the host before it stops it, so no message gets in between the check and the stop.
// It takes inputMu, as a send does, so a send that is being written is seen as the turn it opens.
func (h *host) hold() (idle bool) {
	h.inputMu.Lock()
	defer h.inputMu.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.busyLocked() {
		return false
	}
	h.holding = true
	return true
}

// planStop records that the app is about to stop the host for reason, with the text its exit logs: chat.ByOwner or
// none for a settle, the access a restart starts with or none for one with another model.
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

// busyLocked needs h.mu. A task the agent runs in the background keeps the host busy as a turn does, but a shell does not.
func (h *host) busyLocked() bool {
	return h.turnOpen || len(h.approvals) > 0 || len(h.queued) > 0 || h.rewinding || h.tasks.Working() > 0
}

// setMode asks the agent to change its permission mode to one ModeOf gives, and logs the mode once the agent takes it. For
// an agent whose FullNeedsRestart is set, a change to or from Full is a restart, never this op. It is refused while the host is busy: a turn keeps the mode
// it started with. The request is written under inputMu, as a send is, so no message gets in between the check and the
// write.
func (h *host) setMode(mode string) error {
	access, known := chat.AccessOfMode(mode)
	if !known || mode != chat.ModeOf(access) || access == thread.Full && h.agent.Capabilities().FullNeedsRestart {
		return fmt.Errorf("the mode op does not take %q", mode)
	}
	if h.planOnly && mode != "plan" {
		return errPlanOnly
	}
	got := make(chan error, 1)
	h.inputMu.Lock()
	h.mu.Lock()
	if h.exited {
		h.mu.Unlock()
		h.inputMu.Unlock()
		return h.errExited()
	}
	if h.holding {
		h.mu.Unlock()
		h.inputMu.Unlock()
		return errRestarting
	}
	if h.busyLocked() {
		err := errModeDuringTurn
		if !h.turnOpen && len(h.approvals) == 0 && len(h.queued) == 0 {
			err = errModeWhileSubagents
		}
		h.mu.Unlock()
		h.inputMu.Unlock()
		return err
	}
	was := h.mode
	h.mu.Unlock()
	err := h.conn.SetAccess(access, func(err error) { got <- err })
	h.inputMu.Unlock()
	if err != nil {
		return err
	}
	select {
	case err = <-got:
	case <-time.After(h.requestTimeout):
		// An answer that came in time counts, also when this goroutine saw both only now.
		select {
		case err = <-got:
		default:
			err = fmt.Errorf("%s did not answer the mode change", h.agent.Label())
		}
	}
	if err != nil {
		return err
	}
	h.noteAccess(was, mode)
	h.modeIs(mode)
	return nil
}

// noteAccess keeps the text that the next message tells the agent of its new mode: the Read text for plan, and that plan
// mode is off for one that writes. A change between two modes that write, as one that is none, leaves the note as it is;
// a later switch replaces an unsent one.
func (h *host) noteAccess(was, mode string) {
	if mode == was || was != "" && was != "plan" && mode != "plan" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.accessNote = prompts.Write()
	if mode == "plan" {
		h.accessNote = prompts.Read()
	}
}

// noteUntold keeps the note of mode for an agent whose conversation knows of another one, and drops any other note.
func (h *host) noteUntold(mode string) {
	h.mu.Lock()
	h.accessNote = ""
	h.mu.Unlock()
	if told := toldMode(h.logPath, h.agent.Name()); told != "" {
		h.noteAccess(told, mode)
	}
}

// toldMode is the mode that the conversation of the agent provider in the log at path knows of, "" when none is logged: the one the user's latest message
// found, which told it of every change before, or with no message the one the conversation's system prompt told. That is
// the one the first run began in or, after a rewind to before the first message, the one the run of that rewind did. A
// message sent before a run has its session comes before the run's mode in the log, and told that mode; a run that never
// got its session logs none and told nothing.
func toldMode(path, provider string) string {
	events, err := chat.ReadLog(path, 0, chat.KindStart, chat.KindMode, chat.KindUser, chat.KindRewind)
	if err != nil {
		return ""
	}
	type message struct{ id, mode string }
	untold := func(m message) bool { return m.mode == "" }
	var messages []message
	prompt, began, mode := "", "", ""
	for _, e := range events[chat.Began(events, provider):] {
		switch e.Kind {
		case chat.KindStart:
			began, mode = "", ""
			messages = slices.DeleteFunc(messages, untold)
		case chat.KindMode:
			mode = e.Text
			began, prompt = cmp.Or(began, mode), cmp.Or(prompt, mode)
			for i := range messages {
				messages[i].mode = cmp.Or(messages[i].mode, mode)
			}
		case chat.KindUser:
			messages = append(messages, message{e.ID, mode})
		case chat.KindRewind:
			at := slices.IndexFunc(messages, func(m message) bool { return m.id == e.ID })
			if at < 0 {
				continue
			}
			if at == 0 {
				prompt = began
			}
			messages = messages[:at]
		}
	}
	messages = slices.DeleteFunc(messages, untold)
	if len(messages) == 0 {
		return prompt
	}
	return messages[len(messages)-1].mode
}

// applyFlags asks the agent to merge settings into the ones it runs with. It uses them from its next turn, so a turn that
// runs is no reason to wait.
func (h *host) applyFlags(settings map[string]any) error {
	if len(settings) == 0 {
		return errors.New("the flags op needs settings")
	}
	h.mu.Lock()
	holding, rewinding := h.holding, h.rewinding
	h.mu.Unlock()
	switch {
	case holding:
		return errRestarting
	case rewinding:
		return errRewinding
	}
	ctx, cancel := h.waitForReply()
	defer cancel()
	return h.conn.SetOptions(ctx, settings)
}

// waitForReply is how long an operation waits on the agent's reply.
func (h *host) waitForReply() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), h.requestTimeout)
}

// usage asks the agent for the plan's usage and limits and returns its answer. It holds no lock while it waits, so a
// turn, a send or an approval goes on meanwhile, and nothing of it is logged.
func (h *host) usage() (json.RawMessage, error) {
	ctx, cancel := h.waitForReply()
	defer cancel()
	return h.conn.Usage(ctx)
}

// rewindableLocked says why the host cannot rewind to before the user message id now, nil when it can. It needs h.mu.
func (h *host) rewindableLocked(id string) error {
	switch {
	case h.exited:
		return h.errExited()
	case h.holding:
		return errRestarting
	case h.rewinding:
		return errRewinding
	case h.busyLocked():
		return agent.ErrEditDuringTurn
	case h.before.Holds(id):
		return fmt.Errorf("This message is from before the thread changed to %s, so the chat cannot go back to it", h.agent.Label())
	case !h.conversation.Holds(id):
		return fmt.Errorf("%s's conversation no longer holds this message", h.agent.Label())
	}
	return nil
}

// previewRewind says what a rewind of the files to before the user message id would change, and changes nothing. That
// the files cannot be rewound, as the agent says or because one is outside within, is the answer's reason, not an error:
// the conversation may still rewind.
func (h *host) previewRewind(id, within string) (agent.FileChanges, error) {
	h.mu.Lock()
	err := h.rewindableLocked(id)
	h.mu.Unlock()
	if err != nil {
		return agent.FileChanges{}, err
	}
	changes, err := h.rewindFiles(id, true)
	if err == nil && changes.Reason == "" && within != "" {
		if out := outside(changes.Files, within); out != "" {
			changes.Reason = errOutside(out, within).Error()
		}
	}
	return changes, err
}

// rewindFiles asks the agent to put back the files its turns edited since before the user message id, or with dryRun
// only to say what that would change.
func (h *host) rewindFiles(id string, dryRun bool) (agent.FileChanges, error) {
	ctx, cancel := h.waitForReply()
	defer cancel()
	return h.conn.RewindFiles(ctx, id, dryRun)
}

// putFilesBack puts back the files the agent's turns edited since before the user message id, once a dry run shows that
// every one is inside within.
func (h *host) putFilesBack(id, within string) error {
	changes, err := h.rewindFiles(id, true)
	if err != nil {
		return err
	}
	if changes.Reason != "" {
		return errors.New(changes.Reason)
	}
	if out := outside(changes.Files, within); out != "" {
		return errOutside(out, within)
	}
	changes, err = h.rewindFiles(id, false)
	if err == nil && changes.Reason != "" {
		err = errors.New(changes.Reason)
	}
	return err
}

// rewind takes the agent's conversation back to before the user message id, logs a rewind event and returns the message's
// text. With within set it first puts back the files, all of which must be inside within. While it runs the host takes no
// message, so the newest message it names to the agent stays the newest. The rewind is logged only once the agent says
// the conversation rewound.
//
// A conversation rewind the agent does not answer in time keeps the host rewinding until the agent answers or exits, and
// is logged when the agent says it rewound then.
func (h *host) rewind(id, within string) (string, error) {
	h.inputMu.Lock()
	h.mu.Lock()
	err := h.rewindableLocked(id)
	var to, latest chat.Prompt
	if err == nil {
		h.rewinding = true
		prompts := h.conversation.Prompts
		to, latest = prompts[slices.IndexFunc(prompts, func(p chat.Prompt) bool { return p.ID == id })], prompts[len(prompts)-1]
	}
	h.mu.Unlock()
	h.inputMu.Unlock()
	if err != nil {
		return "", err
	}
	if within != "" {
		if err := h.putFilesBack(id, within); err != nil {
			h.rewound()
			return "", err
		}
	}
	type answer struct {
		conversation string
		err          error
	}
	got := make(chan answer, 1)
	var a answer
	err = h.conn.RewindConversation(agent.Rewind{Message: id, Latest: latest.ID, Reply: to.Reply, Unanswered: to.Unanswered}, func(conversation string, err error) {
		got <- answer{conversation, err}
	})
	if err == nil {
		select {
		case a = <-got:
			err = a.err
		case <-time.After(h.requestTimeout):
			go func() {
				defer h.rewound()
				if a := <-got; a.err == nil {
					h.logRewind(id, a.conversation)
				}
			}()
			err := fmt.Errorf("%s has not answered yet; the chat updates when it does", h.agent.Label())
			if within != "" {
				err = fmt.Errorf("The files were put back. %w", err)
			}
			return "", err
		}
	}
	defer h.rewound()
	switch {
	case err != nil && within != "":
		return "", fmt.Errorf("The files were put back, but the conversation was not: %w", err)
	case err != nil:
		return "", err
	}
	if err := h.logRewind(id, a.conversation); err != nil {
		return "", err
	}
	return to.Text, nil
}

// logRewind logs that the agent's conversation went back to before the user message id, and goes on as conversation when
// that is set.
func (h *host) logRewind(id, conversation string) error {
	_, err := h.publish(chat.Event{Kind: chat.KindRewind, ID: id, Conversation: conversation})
	if err != nil {
		fmt.Fprintf(h.echo, "host: logging the rewind to %s: %v\n", id, err)
		return err
	}
	if h.agent.Capabilities().KeepsPrompt {
		h.mu.Lock()
		mode := h.mode
		h.mu.Unlock()
		h.noteUntold(mode)
	}
	return nil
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

// modeIs logs the agent's permission mode when it is not the one the log holds last. The agent reports the change the host
// asked for as well as its own, so the one the host logs on the agent's reply is not logged twice.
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
	h.inputMu.Lock()
	defer h.inputMu.Unlock()
	h.mu.Lock()
	if h.exited {
		h.mu.Unlock()
		return h.errExited()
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
	// Connection.Allow takes only valid JSON, and a refusal after the log would leave the approval answered.
	if allow && len(input) > 0 && !json.Valid(input) {
		h.mu.Unlock()
		return fmt.Errorf("approval %q has input that is not JSON", id)
	}
	answer := chat.Event{Kind: chat.KindAnswer, ID: id, Text: "deny", Body: message}
	if allow {
		answer.Text, answer.Body, answer.Input = "allow", "", chat.WithoutSecrets(h.approvals[i].Input, given)
	}
	e, err := h.appendLocked(answer)
	if err != nil {
		h.mu.Unlock()
		return err
	}
	h.mu.Unlock()
	h.echoEvent(e)
	if allow {
		return h.conn.Allow(id, input)
	}
	return h.conn.Deny(id, message)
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

// readImages reads each file as an image block's data, refusing one that is too big or not a picture an agent takes.
func readImages(files []string) ([]agent.Image, error) {
	images := make([]agent.Image, 0, len(files))
	for _, path := range files {
		data, err := readLimited(path, MaxImage)
		if err != nil {
			return nil, err
		}
		mime := http.DetectContentType(data)
		if !imageTypes[mime] {
			return nil, fmt.Errorf("%s is not a PNG, JPEG, GIF or WebP image", path)
		}
		images = append(images, agent.Image{Mime: mime, Data: base64.StdEncoding.EncodeToString(data)})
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

// newMessageID is a random UUID v4, the uuid the agent echoes back when it takes the message in.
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

// writeAnswer writes rep, or in its place a refusal with err, which says so when the agent did not know a request.
func writeAnswer(conn net.Conn, rep reply, err error) error {
	if err != nil {
		rep = reply{Error: err.Error(), Unsupported: errors.As(err, new(*agent.Unsupported)), Approval: errors.Is(err, errApprovalWaits), Restarting: errors.Is(err, errRestarting), Rewinding: errors.Is(err, errRewinding)}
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

// echoLine is e as the pane shows it, in the words of the agent name.
func echoLine(name string, e chat.Event) string {
	var s string
	switch e.Kind {
	case chat.KindInit:
		s = "session " + e.ID
	case chat.KindUser:
		s = "you: " + e.Text
	case chat.KindMessage:
		s = name + ": " + e.Text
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
		if e.Quiet {
			s = "subagents ended"
		}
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
		s = name + " exited"
		switch {
		case e.Stop == chat.StopRestart && e.Text == "":
			s = name + " stopped for a restart with another model"
		case e.Stop == chat.StopRestart:
			s = name + " stopped for a restart with access " + e.Text
		case e.Stop == chat.StopSettle:
			s = name + " stopped: the thread settled"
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
