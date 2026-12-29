package codex

import (
	"cmp"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/prompts"
	"github.com/nednella/orchestrator/internal/thread"
)

// message is one that codex has not taken in: one of the host's, or the reason of a denial, whose id the host does not
// know.
type message struct {
	id    string
	input []userInput
	// steered is set once codex holds the message for the open turn. Codex forgets it when that turn is stopped.
	steered bool
	reason  bool
}

type userInput struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	URL  string `json:"url,omitempty"`
}

// turn is codex's open turn. It stays open after codex ended it until its commands are stopped.
type turn struct {
	// id is codex's, "" until codex says it.
	id string
	// opener is the message that started the turn, "" for one that codex starts itself.
	opener string
	// carriesOn is set when the reason of a denial started the turn, in which the host's goes on.
	carriesOn bool
	// shown is set once the turn is the host's too, which it is from its opener, from a message that joined it, or from
	// what codex showed. awaited is the message that opened the host's turn while codex ran this one of its own.
	shown   bool
	awaited string
	// accepted is set once codex answered the turn/start. Codex may have run a turn of its own until then, and early is
	// the end of a turn that came before the answer.
	accepted bool
	early    *ending
	// closed is set once codex refused a message for the turn: the next ones wait for its end.
	closed bool
	// stopping is set once the turn is to stop, and over once codex ended it.
	stopping, over bool
	// goesOn is set when codex ended the turn before it took in why the owner denied something. The host's turn then goes on
	// in a new one of codex's, which the reason opens.
	goesOn bool
	// stopped is set when the turn did not come to its own end.
	stopped bool
	// failure is the latest error codex gave up on.
	failure *turnError
}

// ending is the turn of a turn/completed.
type ending struct {
	ID     string     `json:"id"`
	Status string     `json:"status"`
	Error  *turnError `json:"error"`
}

func (c *connection) Send(m agent.Message) error {
	waits := &message{id: m.ID}
	for _, image := range m.Images {
		waits.input = append(waits.input, userInput{Type: "image", URL: "data:" + image.Mime + ";base64," + image.Data})
	}
	if m.Text != "" {
		waits.input = append(waits.input, userInput{Type: "text", Text: m.Text})
	}
	return c.rpc.Do(func() {
		c.waiting = append(c.waiting, waits)
		if c.turn != nil && !c.turn.shown && c.turn.awaited == "" {
			c.turn.awaited = m.ID
		}
		c.flush()
	})
}

// flush gives codex the oldest message it does not hold, one at a time, so that they stay in order: into the open turn,
// or as the start of a new one. A reason that outlived its turn otherwise waits for the next message.
func (c *connection) flush() {
	// A codex that orchestrator ends reads no more.
	leaving := c.failure != nil || c.ctx.Err() != nil
	if !c.ready || leaving || c.sending {
		return
	}
	switch t := c.turn; {
	case t == nil:
		if i := c.reasons(); i < len(c.waiting) {
			c.startTurn(c.waiting[i])
		}
	case t.goesOn:
		c.startTurn(c.waiting[0])
	case t.id != "" && !t.closed && !t.stopping && !t.over:
		if i := slices.IndexFunc(c.waiting, func(m *message) bool { return !m.steered }); i >= 0 {
			c.steer(t, c.waiting[i])
		}
	}
}

// startTurn opens a turn with the reasons that wait, and m. The host is told at once, and not at codex's echo of m:
// Interrupt then knows from the messages that were queued at a stop whether the stop was for this turn or for the one
// before it.
func (c *connection) startTurn(m *message) {
	t := &turn{opener: m.id, carriesOn: m.reason, shown: true}
	if c.turn != nil {
		t.awaited = c.turn.awaited
	}
	c.turn, c.sending = t, true
	var input []userInput
	for _, note := range c.untold {
		input = append(input, userInput{Type: "text", Text: note})
	}
	var reasons []*message
	c.waiting = slices.DeleteFunc(c.waiting, func(w *message) bool {
		if w != m && !w.reason {
			return false
		}
		input = append(input, w.input...)
		if w.reason {
			reasons = append(reasons, w)
		}
		return true
	})
	if !m.reason {
		c.openedWith[m.id] = reasons
	}
	c.host.Taken(m.id)
	c.call("turn/start", map[string]any{
		"threadId": c.thread, "clientUserMessageId": m.id, "input": input, "effort": c.effort, "summary": "auto",
		"approvalPolicy": approvalPolicy, "approvalsReviewer": approvalsReviewer,
		"sandboxPolicy": c.sandbox(),
	}, func(r json.RawMessage, err error) {
		if c.rpc.Ended() {
			return
		}
		c.sending = false
		if err != nil {
			// The chat still shows the denials, so their reasons go with the next message.
			c.waiting = slices.Concat(reasons, c.waiting)
			c.endTurn(t, reason(err).Error(), true)
			return
		}
		var reply struct {
			Turn ending `json:"turn"`
		}
		_ = json.Unmarshal(r, &reply)
		t.accepted, c.untold = true, nil
		c.name(t, reply.Turn.ID)
		if t.early != nil && t.early.ID == t.id {
			c.completed(t, *t.early)
			return
		}
		if t.stopping {
			c.interrupt(t)
		}
		c.flush()
	})
}

// sandbox is the one of a turn. Read and Supervised have the same, in which a change of a file always asks: one that may
// write in the folder would let a Supervised thread edit without asking.
func (c *connection) sandbox() map[string]any {
	if c.access == thread.Full {
		return map[string]any{"type": "dangerFullAccess"}
	}
	return map[string]any{"type": "readOnly", "networkAccess": false}
}

// steer gives codex m for the open turn. A refusal says that the turn ends or takes no messages, and m waits for the
// next one.
func (c *connection) steer(t *turn, m *message) {
	c.sending = true
	c.call("turn/steer", map[string]any{
		"threadId": c.thread, "expectedTurnId": t.id, "clientUserMessageId": m.id, "input": m.input,
	}, func(_ json.RawMessage, err error) {
		if c.rpc.Ended() {
			return
		}
		c.sending = false
		if err != nil {
			c.logf("codex keeps a message for the next turn: %v", err)
			t.closed = true
		} else {
			m.steered = c.turn == t && !t.over
		}
		c.flush()
	})
}

// joined handles codex's echo of the message id, which it has now put into the conversation of its open turn.
func (c *connection) joined(id string) {
	if !c.saved {
		c.saved = true
		c.tellSession()
	}
	i := slices.IndexFunc(c.waiting, func(m *message) bool { return m.id == id })
	if i < 0 {
		return
	}
	m := c.waiting[i]
	if c.host.Joins(id) {
		c.turn.shown = true
		c.take(id)
		return
	}
	// The owner stopped the turn before the message joined it, of which Interrupt tells only later. The message has the
	// next turn, and codex has its words already.
	m.input = []userInput{{Type: "text", Text: prompts.StoppedOver()}}
	c.stopTurn()
}

func (c *connection) name(t *turn, id string) { t.id, c.latest = id, id }

// isOpen reports whether id is the open turn's, which codex has not ended.
func (c *connection) isOpen(id string) bool { return c.turn != nil && !c.turn.over && c.turn.id == id }

// readTurn is the turn of a turn/started or a turn/completed.
func readTurn(params json.RawMessage) ending {
	var p struct {
		Turn ending `json:"turn"`
	}
	_ = json.Unmarshal(params, &p)
	return p.Turn
}

func (c *connection) turnStarted(params json.RawMessage) {
	started := readTurn(params)
	switch {
	case c.turn == nil:
		c.turn = &turn{accepted: true}
		c.name(c.turn, started.ID)
		c.flush()
	case !c.turn.accepted:
		c.name(c.turn, started.ID)
	}
}

func (c *connection) turnCompleted(params json.RawMessage) {
	e := readTurn(params)
	switch t := c.turn; {
	case t == nil:
	case !t.accepted:
		t.early = &e
	case t.id == e.ID && !t.over:
		c.completed(t, e)
	}
}

// completed handles codex's end of t. The commands that t ran go on in codex, so a stop ends each of them first.
func (c *connection) completed(t *turn, e ending) {
	t.over = true
	c.endCount(&c.tally, cmp.Or(e.Error, t.failure))
	c.withdraw(func(a *ask) bool { return a.by == nil })
	for _, m := range c.waiting {
		m.steered = false
	}
	t.stopped = t.stopping || e.Status == "interrupted"
	if t.stopping {
		c.stopCommands(func() { c.endTurn(t, "", true) })
		return
	}
	switch e.Status {
	case "completed":
		if c.reasons() > 0 {
			c.closeTexts(nil)
			c.leaveBehind(nil, false)
			t.goesOn = true
			c.flush()
			return
		}
		c.endTurn(t, "", false)
	case "interrupted":
		why := "Codex stopped the turn"
		if e.Error != nil {
			why = e.Error.sentence()
		}
		c.stopCommands(func() { c.endTurn(t, why, true) })
	default:
		c.endTurn(t, cmp.Or(e.Error, t.failure, &turnError{}).sentence(), true)
	}
}

// endTurn ends t, once, and the host's turn with it, unless that is of a message which has yet to get its own.
func (c *connection) endTurn(t *turn, why string, failed bool) {
	if c.turn != t {
		return
	}
	c.closeTexts(nil)
	left := c.leaveBehind(nil, t.stopped)
	c.turn = nil
	if t.shown && !c.waits(t.awaited) {
		c.host.Event(chat.Event{Kind: chat.KindTurnEnd, Error: failed, Text: why})
	}
	if t.stopped {
		c.note(mayStillRun(left))
	}
	c.flush()
}

// mayStillRun is the note about the commands that codex did not stop, "" when there are none.
func mayStillRun(commands []string) string {
	if len(commands) == 0 {
		return ""
	}
	return "Codex did not stop this command, which may still run: " + strings.Join(commands, ", ")
}

// note tells the owner text in the chat, if there is any.
func (c *connection) note(text string) {
	if text != "" {
		c.host.Event(chat.Event{Kind: chat.KindNote, Text: text})
	}
}

// failed keeps the error of the open turn that codex gave up on. One that it tries again after is only logged.
func (c *connection) failed(params json.RawMessage) {
	var p struct {
		Error  turnError `json:"error"`
		Again  bool      `json:"willRetry"`
		TurnID string    `json:"turnId"`
	}
	_ = json.Unmarshal(params, &p)
	c.logf("codex: %s", p.Error.Message)
	if !p.Again && c.isOpen(p.TurnID) {
		c.turn.failure = &p.Error
	}
}

// Interrupt stops the turn. The messages codex has not taken in have the next ones. Before the thread is open, a stop
// takes back the oldest message, which is one of the queued ones when an earlier stop took back the one that opened the
// host's turn.
func (c *connection) Interrupt(queued []string) error {
	return c.rpc.Do(func() {
		if !c.ready {
			if len(c.waiting) == 0 {
				return
			}
			id := c.waiting[0].id
			c.take(id)
			if slices.Contains(queued, id) {
				c.host.Dropped([]string{id})
			} else {
				c.host.Event(chat.Event{Kind: chat.KindTurnEnd, Error: true})
			}
			return
		}
		// A message that was queued at the stop and has a turn by now came after the turn that the stop was for.
		if c.turn != nil && !slices.Contains(queued, c.turn.opener) {
			// The stop is for the message that opened the host's turn, so that goes with codex's own.
			if !slices.Contains(queued, c.turn.awaited) && c.take(c.turn.awaited) != nil {
				c.turn.shown = true
			}
			c.stopTurn()
		}
	})
}

func (c *connection) stopTurn() {
	t := c.turn
	if t != nil && t.goesOn {
		c.endTurn(t, "", true)
	}
	if t == nil || t.stopping || t.over {
		return
	}
	t.stopping = true
	c.rpc.After(c.limits.stopLimit, func() {
		if c.turn == t && !t.over {
			c.fail(errors.New("Codex did not stop its turn, so orchestrator ended it: your next message starts it again"))
		}
	})
	if t.accepted {
		c.interrupt(t)
	}
}

// interrupt has codex end t. Codex refuses while it has named the turn but not begun it, so a refusal is no answer.
func (c *connection) interrupt(t *turn) {
	if c.turn != t || t.over {
		return
	}
	c.call("turn/interrupt", map[string]string{"threadId": c.thread, "turnId": t.id}, func(_ json.RawMessage, err error) {
		if err != nil && !c.rpc.Ended() {
			c.logf("codex did not take a stop: %v", err)
			c.rpc.After(200*time.Millisecond, func() { c.interrupt(t) })
		}
	})
}

// stopCommands ends the commands of the turn that is over, which codex leaves running, and then calls done.
func (c *connection) stopCommands(done func()) {
	c.rpc.After(c.limits.stopLimit, done)
	if len(c.unnamed()) == 0 {
		c.terminate(done)
		return
	}
	c.running(c.thread, func(commands []running, err error) {
		if err != nil {
			c.terminate(done)
			return
		}
		for _, running := range commands {
			for _, call := range c.callsOf(nil, running.Item) {
				call.process = running.Process
			}
		}
		for _, call := range c.unnamed() {
			c.finish(call, whyStopped, true)
		}
		c.terminate(done)
	})
}

// running is a command that codex runs.
type running struct {
	Item    string `json:"itemId"`
	Process string `json:"processId"`
	Command string `json:"command"`
}

// running asks codex which commands of the thread run. found is not called when codex ends first.
func (c *connection) running(thread string, found func([]running, error)) {
	c.call("thread/backgroundTerminals/list", map[string]string{"threadId": thread}, func(r json.RawMessage, err error) {
		if c.rpc.Ended() {
			return
		}
		var reply struct {
			Running []running `json:"data"`
		}
		if err == nil {
			err = json.Unmarshal(r, &reply)
		}
		if err != nil {
			c.logf("codex did not tell which commands run: %v", err)
		}
		found(reply.Running, err)
	})
}

// end has codex end a process of the thread. terminated is false when codex knows none or could not end it. done is not
// called when codex ends first.
func (c *connection) end(thread, process string, done func(terminated bool, err error)) {
	c.call("thread/backgroundTerminals/terminate", map[string]string{"threadId": thread, "processId": process}, func(r json.RawMessage, err error) {
		if c.rpc.Ended() {
			return
		}
		var reply struct {
			Terminated bool `json:"terminated"`
		}
		_ = json.Unmarshal(r, &reply)
		if err != nil {
			c.logf("codex did not stop a command: %v", err)
		}
		done(reply.Terminated, err)
	})
}

// unnamed are the commands of the turn whose process codex has not named: it names none of a command that needed an
// approval until that ends.
func (c *connection) unnamed() []*call {
	return slices.DeleteFunc(slices.Clone(c.calls), func(call *call) bool {
		return call.by != nil || call.command == "" || call.process != "" || call.background
	})
}

// terminate ends the commands of the turn whose process it knows, and then calls done.
func (c *connection) terminate(done func()) {
	left := 1
	stopped := func() {
		if left--; left == 0 {
			done()
		}
	}
	for _, call := range slices.Clone(c.calls) {
		if call.by != nil || call.background || call.process == "" {
			continue
		}
		left++
		c.end(c.thread, call.process, func(terminated bool, err error) {
			if err == nil && !terminated {
				c.lose(call)
			} else if terminated && slices.Contains(c.calls, call) && !call.background {
				c.finish(call, whyStopped, true)
			}
			stopped()
		})
	}
	stopped()
}

// turnError is why a turn failed. Info is a name, or an object with one key, the name, and details.
type turnError struct {
	Message string          `json:"message"`
	Info    json.RawMessage `json:"codexErrorInfo"`
}

func (e turnError) sentence() string {
	var status map[string]struct {
		HTTP int `json:"httpStatusCode"`
	}
	_ = json.Unmarshal(e.Info, &status)
	signedOut := string(e.Info) == `"unauthorized"`
	for _, detail := range status {
		signedOut = signedOut || detail.HTTP == 401
	}
	if signedOut {
		return errSignedOut.Error()
	}
	return cmp.Or(strings.TrimSpace(e.Message), "Codex ended the turn with an error and gave no reason")
}

// reason is a refusal of codex's in words for the owner.
func reason(err error) error {
	switch {
	case strings.HasPrefix(err.Error(), "no rollout found"):
		return errGone
	case strings.Contains(err.Error(), "already has an active writer"):
		return errInUse
	case strings.HasPrefix(err.Error(), "turn not found"):
		return errNotHeld
	case strings.Contains(err.Error(), "identifies an in-progress turn"):
		return errUnfinished
	}
	return errors.New("Codex refused: " + err.Error())
}
