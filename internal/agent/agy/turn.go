package agy

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/rpc"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/prompts"
	"github.com/nednella/orchestrator/internal/usage"
)

const (
	// maxImages is how many bytes of images agy takes in one prompt.
	maxImages = 30 << 20
	// maxRefusals is how many edits of one Read turn the connection explains, so that a model that tries on and on ends.
	maxRefusals = 3
	// busyTries is how often a prompt is sent again that agy refused because it was busy.
	busyTries = 50
)

const whyCancelled = "Antigravity cancelled the turn"

var errImages = errors.New("Antigravity takes at most 30 MB of images in one message")

// turn is what the connection knows of agy's turn. agy answers a prompt when it ends its work or when another prompt
// joins it, so the turn ends with the answer that leaves no prompt open.
type turn struct {
	// prompts are the ones agy has not answered, oldest first.
	prompts []*prompt
	// worked is set once agy does something for the turn's first prompt. A second one sent before may overtake it.
	worked bool
	// spent is what agy said it used so far for the oldest prompt.
	spent usage.Tokens
	// held are the prompts that wait to be sent.
	held []*prompt
	// busy is set while a prompt that agy refused waits to be sent again.
	busy bool
	// reasons are why tools were denied since agy last heard: agy takes none with a denial, so they go to it as the next
	// prompt of the same turn.
	reasons  []string
	refusals int
	// halted is set when a denial ends agy's turn, until the next prompt.
	halted bool
	// wrote is the step of the latest piece of text, and split the one it was at when the latest message of the host's
	// joined. The rest of that text has no uuid, since a fork at the step ends before the message.
	wrote, split string
	// own is set while agy works with no prompt open, as when a daemon of its own ended.
	own         bool
	interrupted bool
	// overtaken is the message that was joining when the turn was stopped, which has the next turn, until agy works on it.
	// agy may cancel it too.
	overtaken *prompt
	// timer ends a turn that agy does not end itself.
	timer *time.Timer
}

// prompt is one session/prompt: a message of the host's, or with no id the reasons of a denial.
type prompt struct {
	id     string
	blocks []block
	tries  int
	// taken is set once the prompt belongs to the open turn, which a stop ends with it.
	taken bool
}

type block struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	Mime string `json:"mimeType,omitempty"`
	Data string `json:"data,omitempty"`
}

func (c *connection) Send(m agent.Message) error {
	size := 0
	p := &prompt{id: m.ID}
	for _, image := range m.Images {
		size += base64.StdEncoding.DecodedLen(len(image.Data))
		p.blocks = append(p.blocks, block{Type: "image", Mime: image.Mime, Data: image.Data})
	}
	if m.Text != "" {
		p.blocks = append(p.blocks, block{Type: "text", Text: m.Text})
	}
	if size > maxImages {
		if err := c.rpc.Do(func() { c.unsent(m.ID) }); err != nil {
			return err
		}
		return errImages
	}
	return c.rpc.Do(func() {
		c.held = append(c.held, p)
		c.flush()
	})
}

// unsent ends the wait of the host, which has logged the message id, on one that is too large to send.
func (c *connection) unsent(id string) {
	c.host.Dropped([]string{id})
	if !c.turnOpen() && len(c.held) == 0 {
		c.host.Event(chat.Event{Kind: chat.KindTurnEnd, Error: true, Text: errImages.Error()})
	}
}

func (c *connection) turnOpen() bool { return len(c.prompts) > 0 || c.own }

func (c *connection) openOwnTurn() {
	if len(c.prompts) == 0 {
		c.own = true
	}
}

// canPrompt reports whether agy takes a prompt now. It refuses one while an approval waits, and takes several that join
// at once in any order, so one joins at a time.
func (c *connection) canPrompt() bool {
	return c.ready && !c.busy && !c.interrupted && len(c.asks) == 0 && (len(c.prompts) == 0 || len(c.prompts) == 1 && c.worked)
}

// flush sends what waits: the reasons of denials first, which wait for the answer to an open prompt that a denial ends.
func (c *connection) flush() {
	if len(c.reasons) > 0 {
		if !c.canPrompt() || c.halted && len(c.prompts) > 0 {
			return
		}
		c.tellReasons()
	}
	if len(c.held) > 0 && c.canPrompt() {
		p := c.held[0]
		c.held = c.held[1:]
		c.prompt(p)
	}
}

func (c *connection) prompt(p *prompt) {
	c.halted = false
	c.prompts = append(c.prompts, p)
	if len(c.prompts) == 1 {
		c.worked, c.own, c.spent = false, false, usage.Tokens{}
		c.opened(p)
	}
	c.call("session/prompt", map[string]any{"sessionId": c.session.id, "prompt": p.blocks}, func(r result, err error) { c.responded(p, r, err) })
	c.rest(false)
}

// opened tells the host that p, now the oldest open prompt, has the turn. When the owner stopped the turn before that, of
// which Interrupt tells only later, the turn ends here, and p has the next one.
func (c *connection) opened(p *prompt) {
	if p.id != "" && !p.taken && !c.host.Joins(p.id) {
		c.overtaken = p
		c.cancel()
		c.endTurn("", true)
	}
	c.taken(p)
}

// taken tells the host that agy has p.
func (c *connection) taken(p *prompt) {
	p.taken = true
	if p.id != "" {
		c.host.Taken(p.id)
	}
}

// responded handles agy's answer to p. While another prompt is open, it says that agy took that one in.
func (c *connection) responded(p *prompt, r result, err error) {
	at := slices.Index(c.prompts, p)
	if at < 0 || c.rpc.Ended() || c.ctx.Err() != nil {
		return
	}
	if busy(err) && p.tries < busyTries && !(c.interrupted && p.taken) {
		c.again(p, at)
		return
	}
	refused := err != nil && at > 0
	c.prompts = slices.Delete(c.prompts, at, at+1)
	if refused {
		c.logf("agy refused a message: %v", err)
		c.host.Dropped([]string{p.id})
		c.flush()
		return
	}
	c.closeText()
	why, failed := outcome(r, err)
	if p == c.overtaken && why == whyCancelled {
		// agy keeps the message in the conversation, so it is not sent again.
		p.blocks = []block{{Type: "text", Text: prompts.StoppedOver()}}
		c.overtaken = nil
		c.openOwnTurn()
		c.held = slices.Insert(c.held, 0, p)
		c.flush()
		return
	}
	c.taken(p)
	if len(c.prompts) > 0 {
		if err != nil {
			c.logf("agy answered an earlier message: %v", err)
		}
		c.spent = usage.Tokens{}
		c.split = c.wrote
		if c.prompts[0] == c.overtaken {
			c.endTurn("", true)
		}
		c.opened(c.prompts[0])
		c.rest(false)
		c.flush()
		return
	}
	if c.interrupted {
		why, failed = "", true
	}
	c.over(why, failed)
}

// busy reports whether agy refused a prompt because it waits on an answer, also on one it was just given, or because it
// is still stopping.
func busy(err error) bool {
	var refused *rpc.Error
	return errors.As(err, &refused) && refused.Code == codeBusy &&
		(strings.Contains(refused.Message, "waiting for a permission or question answer") || strings.Contains(refused.Message, "is being cancelled"))
}

// again sends p, which is open at at, a little later.
func (c *connection) again(p *prompt, at int) {
	c.prompts = slices.Delete(c.prompts, at, at+1)
	c.openOwnTurn()
	p.tries++
	c.held = slices.Insert(c.held, 0, p)
	c.busy = true
	c.rpc.After(c.limits.busyRetry, func() {
		c.busy = false
		c.flush()
	})
	if c.interrupted && len(c.prompts) == 0 {
		c.endTurn("", true)
	}
}

// outcome is why a prompt that agy answered failed, in words for the owner, and whether it did.
func outcome(r result, err error) (why string, failed bool) {
	if err != nil {
		return err.Error(), true
	}
	var answer struct {
		Stop string `json:"stopReason"`
	}
	_ = json.Unmarshal(r, &answer)
	switch answer.Stop {
	case "end_turn":
		return "", false
	case "cancelled":
		return whyCancelled, true
	case "refusal":
		return "Antigravity refused to go on. The plan's limit may be used up: `agy usage` shows it", true
	case "max_tokens":
		return "The reply reached the model's length limit", true
	case "max_turn_requests":
		return "The turn reached Antigravity's limit of steps", true
	}
	return "Antigravity ended the turn: " + answer.Stop, true
}

// denied keeps why the owner or the connection denied a tool, once for several denied for one reason.
func (c *connection) denied(reason string) {
	if reason != "" && !slices.Contains(c.reasons, reason) {
		c.reasons = append(c.reasons, reason)
	}
	c.rest(false)
	c.flush()
}

// tellReasons gives agy the reasons it has not heard, as a prompt, and reports whether there were any.
func (c *connection) tellReasons() bool {
	if len(c.reasons) == 0 {
		return false
	}
	text := strings.Join(c.reasons, "\n\n")
	c.reasons = nil
	c.prompt(&prompt{blocks: []block{{Type: "text", Text: text}}, taken: true})
	return true
}

// over goes on with the reasons agy has not heard, and else ends the turn.
func (c *connection) over(why string, failed bool) {
	if failed || c.interrupted || !c.tellReasons() {
		c.endTurn(why, failed)
	}
}

func (c *connection) endTurn(why string, failed bool) {
	c.closeText()
	c.stopTimer()
	c.withdraw(func(*ask) bool { return true })
	c.endAgents(failed)
	c.leaveBehind(c.interrupted)
	c.reasons = nil
	c.worked, c.own, c.interrupted, c.halted, c.refusals = false, false, false, false, 0
	c.host.Event(chat.Event{Kind: chat.KindTurnEnd, Error: failed, Text: why})
	c.flush()
}

// Interrupt stops the turn. agy then stops everything it runs, its daemons too, so with no turn open there is nothing to
// interrupt. The messages it has not taken in follow as a turn of their own. Before the session is ready, a stop takes
// back the oldest message, which is one of the queued ones when an earlier stop took back the one that opened the turn.
func (c *connection) Interrupt(queued []string) error {
	return c.rpc.Do(func() {
		if !c.ready && len(c.held) > 0 {
			id := c.held[0].id
			c.held = c.held[1:]
			if slices.Contains(queued, id) {
				c.host.Dropped([]string{id})
			} else {
				c.host.Event(chat.Event{Kind: chat.KindTurnEnd, Error: true})
			}
			return
		}
		// A message that was queued at the stop and has a turn by now came after the turn that the stop was for.
		has := func(p *prompt) bool { return p.taken && slices.Contains(queued, p.id) }
		if !c.turnOpen() || slices.ContainsFunc(c.prompts, has) || slices.ContainsFunc(c.held, has) {
			return
		}
		c.overtaken = nil
		if len(c.prompts) > 1 && !c.prompts[1].taken {
			c.overtaken = c.prompts[1]
		}
		c.cancel()
		if len(c.prompts) == 0 {
			c.endTurn("", true)
			return
		}
		c.rest(false)
	})
}

// cancel stops all that agy does. agy withdraws no approval and tells no end of what it stops.
func (c *connection) cancel() {
	c.rpc.Notify("session/cancel", map[string]any{"sessionId": c.session.id})
	c.interrupted, c.reasons = true, nil
	c.held = slices.DeleteFunc(c.held, func(p *prompt) bool { return p.taken })
	c.closeText()
	c.withdraw(func(*ask) bool { return true })
	c.endAgents(true)
	c.stopTasks()
}

// withdraw cancels the approvals that match, for the owner and for agy.
func (c *connection) withdraw(match func(*ask) bool) {
	c.asks = slices.DeleteFunc(c.asks, func(a *ask) bool {
		if !match(a) {
			return false
		}
		if a.form != nil {
			c.rpc.Reply(a.request, declined)
		} else {
			c.rpc.Reply(a.request, cancelledOutcome)
		}
		c.host.Event(chat.Event{Kind: chat.KindCancel, ID: a.id})
		return true
	})
}

// rest waits, from now on, for the end of a turn that agy does not end itself. replied says that a reply of agy's just
// ended: agy then goes on only with a tool call or the work of a subagent, and after a denial with nothing.
func (c *connection) rest(replied bool) {
	c.stopTimer()
	if !c.turnOpen() {
		return
	}
	d := c.limits.silence
	switch {
	case c.interrupted:
		d = c.limits.cancelGrace
	case len(c.prompts) > 0:
		d = c.limits.promptSilence
	case (replied || c.halted) && len(c.agents) == 0:
		d = c.limits.quiet
	}
	var timer *time.Timer
	timer = c.rpc.After(d, func() {
		if c.timer == timer {
			c.rested()
		}
	})
	c.timer = timer
}

// callRuns reports whether agy waits on the result of a tool call.
func (c *connection) callRuns() bool {
	return slices.ContainsFunc(c.calls, func(call *call) bool { return !call.background && !call.daemon() })
}

func (c *connection) stopTimer() {
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
}

// rested ends a turn in which agy has long written nothing. That is no end while a tool runs, which may take hours, or
// an approval waits.
func (c *connection) rested() {
	switch {
	case c.interrupted:
		c.takeAll()
		c.endTurn("", true)
	case len(c.asks) > 0 || c.callRuns():
	case len(c.prompts) == 0:
		c.over("", false)
	default:
		c.cancel()
		c.takeAll()
		c.endTurn("Antigravity stopped answering", true)
	}
}

// takeAll takes every open prompt as answered.
func (c *connection) takeAll() {
	for _, p := range c.prompts {
		c.taken(p)
	}
	c.prompts = nil
}
