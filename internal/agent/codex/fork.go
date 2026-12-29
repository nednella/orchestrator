package codex

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/rpc"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/prompts"
)

var (
	errNotHeld    = errors.New("Codex's conversation does not hold this message")
	errUnfinished = errors.New("Codex never ended the turn of this reply, so a fork cannot start there")
	errJoined     = errors.New("This message joined a turn that already ran, and Codex can go back only to before a whole turn: edit the message before it that started a turn")
	errNotStarted = errors.New("Codex did not start")
	errEditEnded  = errors.New("Codex ended before it took the messages back, so the chat stays as it was: your next message starts it again")
	errEditBroke  = errors.New("Codex could not finish the edit, so orchestrator ended it: your next message starts it again")
	errEditLate   = errors.New("Codex did not finish the edit in time, so orchestrator ended it: your next message starts it again")
	errEditDone   = errors.New("The messages are taken back, but Codex did not finish the edit, so orchestrator ended it: your next message starts it again")
	errEditUnsure = errors.New("orchestrator could not find out whether Codex took the messages back: edit the message again before you send a new one")
)

// codeRefused is the code of the errors after which codex goes on as before.
const codeRefused = -32600

// checkLimit is how long a second codex may take to say what the conversation holds.
const checkLimit = 20 * time.Second

// replyUUID names the turn beside the reply, since codex forks after a whole turn.
func replyUUID(turn, item string) string { return turn + "/" + item }

// turnOf is the turn of the reply with the uuid, "" for no uuid of replyUUID's.
func turnOf(uuid string) string {
	turn, _, ok := strings.Cut(uuid, "/")
	if !ok {
		return ""
	}
	return turn
}

// RewindConversation takes back the turn that the message started, and all after it. The conversation keeps its id.
func (c *connection) RewindConversation(r agent.Rewind, done func(conversation string, err error)) error {
	return c.rpc.Do(func() { c.whenReady(func() { c.rewind(r, func(err error) { done("", err) }) }) })
}

func (c *connection) rewind(r agent.Rewind, done func(error)) {
	switch {
	case !c.ready:
		done(errNotStarted)
		return
	case c.turn != nil:
		done(agent.ErrEditDuringTurn)
		return
	}
	over := false
	answer := done
	done = func(err error) {
		over = true
		if err == nil {
			// The chat still shows why the owner denied something before the message, which codex has no longer.
			c.waiting = slices.Clone(c.openedWith[r.Message])
			if c.failure != nil {
				c.failure = errEditDone
			}
		}
		answer(err)
	}
	if !c.saved {
		done(nil)
		return
	}
	c.rpc.After(c.limits.editLimit, func() {
		if !over {
			c.fail(errEditLate)
		}
	})
	findTurn(c.call, c.thread, r, func(turn, before string, err error) {
		switch {
		case c.rpc.Ended():
			done(cmp.Or(c.failure, errEditEnded))
		case err != nil:
			done(err)
		// Codex ends a turn that runs in place of a refusal, and one of its own may have begun.
		case c.turn != nil:
			done(agent.ErrEditDuringTurn)
		case turn == "":
			done(nil)
		default:
			c.revert(r, turn, before, done)
		}
	})
}

// heldItem is one item of codex's list of what the conversation holds.
type heldItem struct {
	Turn string `json:"turnId"`
	Item struct {
		Type     string      `json:"type"`
		ClientID string      `json:"clientId"`
		Content  []userInput `json:"content"`
	} `json:"item"`
}

// overtaken reports whether the item stands for a message that a stop overtook, whose words are in the turn before.
func (h heldItem) overtaken() bool {
	return slices.ContainsFunc(h.Item.Content, func(in userInput) bool { return in.Text == prompts.StoppedOver() })
}

// findTurn finds the turn that the message r names started, and the one before it, "" for none. It gives no turn when
// codex holds neither the message nor a later one: a turn that codex refused was never in the conversation, and an
// earlier edit may have failed only once its turns were gone.
func findTurn(call caller, thread string, r agent.Rewind, found func(turn, before string, err error)) {
	turn, holdsLater := "", false
	var list func(cursor string)
	list = func(cursor string) {
		params := map[string]any{"threadId": thread, "sortDirection": "desc", "limit": 100}
		if cursor != "" {
			params["cursor"] = cursor
		}
		call("thread/items/list", params, func(answer json.RawMessage, err error) {
			var page struct {
				Data []heldItem `json:"data"`
				Next string     `json:"nextCursor"`
			}
			if err == nil {
				err = json.Unmarshal(answer, &page)
			}
			if err != nil {
				found("", "", reason(err))
				return
			}
			for _, h := range page.Data {
				switch id := h.Item.ClientID; {
				case turn != "" && h.Turn != turn:
					found(turn, h.Turn, nil)
					return
				// Codex makes the conversation shorter before it adds the message that has no room.
				case turn != "" && h.Item.Type != "contextCompaction", id == r.Message && h.overtaken():
					found("", "", errJoined)
					return
				case id == r.Message:
					turn = h.Turn
				case slices.Contains(r.Later, id):
					holdsLater = true
				}
			}
			switch {
			case page.Next != "":
				list(page.Next)
			case turn == "" && holdsLater:
				found("", "", errNotHeld)
			default:
				found(turn, "", nil)
			}
		})
	}
	list("")
}

// revert takes the turn and all after it back, to the end of the turn before. Codex loads the conversation again for it,
// which ends its commands and starts the MCP servers again.
func (c *connection) revert(r agent.Rewind, turn, before string, done func(error)) {
	c.reverting = func() { c.checkRevert(r, done) }
	c.call("thread/revert", map[string]string{"threadId": c.thread, "beforeTurnId": turn}, func(_ json.RawMessage, err error) {
		if c.rpc.Ended() {
			return
		}
		// Codex ends its commands before it looks at the turn, so also when it then refuses.
		for _, call := range c.calls {
			c.host.Event(chat.Event{Kind: chat.KindTaskEnd, ID: call.id, Parent: call.id, Error: true, Stop: chat.TaskStopped})
		}
		c.calls = nil
		var refused *rpc.Error
		if errors.As(err, &refused) && refused.Code != codeRefused {
			c.logf("codex did not finish an edit: %v", err)
			c.fail(errEditBroke)
			return
		}
		c.reverting = nil
		if err != nil {
			done(reason(err))
			return
		}
		c.spent, c.counted = c.totals[before]
		// Nothing was used before the first turn.
		c.counted = c.counted || before == ""
		c.untold = c.notes
		done(nil)
	})
}

// checkRevert ends an edit whose revert codex did not confirm before it ended. Codex takes the turns back before it opens
// the conversation again, so a codex of its own, which opens none, looks whether they are gone. The host waits for the
// answer also when it is to end, since no later run would ask.
func (c *connection) checkRevert(r agent.Rewind, done func(error)) {
	held := false
	err := askAlone(context.WithoutCancel(c.ctx), checkLimit, c.start.Argv, c.start.Env, func(call caller, answered func(error)) {
		findTurn(call, c.thread, r, func(turn, _ string, err error) {
			held = turn != ""
			answered(err)
		})
	})
	switch {
	case err != nil:
		c.logf("codex did not tell what the conversation holds: %v", err)
		c.failure = errEditUnsure
		done(errEditUnsure)
	case held:
		done(cmp.Or(c.failure, errEditEnded))
	default:
		done(nil)
	}
}
