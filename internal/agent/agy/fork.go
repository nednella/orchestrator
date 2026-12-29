package agy

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/rpc"
)

// jetBrainsMeta names the message a fork ends at. It is a key agy has for JetBrains's editors, which the protocol does
// not know, and agy's only way to fork anywhere but at the end. An agy before 1.5.28 ignores it and copies the whole
// conversation, so each fork is checked. agy keeps the whole turn of the message, up to the next message of the user's.
type jetBrainsMeta struct {
	Air struct {
		Fork struct {
			Message string `json:"messageId"`
		} `json:"fork"`
	} `json:"air"`
}

var (
	errNoFork     = errors.New("This version of Antigravity cannot fork at a message: run `agy update` in a terminal")
	errNotHeld    = errors.New("Antigravity's conversation does not hold this message")
	errInTurn     = errors.New("Antigravity can go on only from its last reply before a message of yours")
	errUnanswered = errors.New("Antigravity cannot go back to right after a message it did not reply to: edit that message")
)

// messageUUID is the uuid of agy's message step-<n> in the session: it begins with the session's first 8 digits, since
// the steps of a new session begin again, and its last 12 are n in hexadecimal. It is "" for any other id.
func messageUUID(session, id string) string {
	step, ok := strings.CutPrefix(id, "step-")
	n, err := strconv.ParseUint(step, 10, 48)
	if !ok || err != nil {
		return ""
	}
	return fmt.Sprintf("%.8s-0000-4000-8000-%012x", session, n)
}

// stepOf is agy's id of the message with the uuid, "" for no uuid of messageUUID's. A step keeps its number in a fork.
func stepOf(uuid string) string {
	n, err := strconv.ParseUint(uuid[strings.LastIndex(uuid, "-")+1:], 16, 48)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("step-%d", n)
}

// fork copies the conversation from up to the end of the turn of its message at, and opens the copy. done gets the
// copy once agy's replay of it shows that it ends there.
func (c *connection) fork(from, at string, done func(session, error)) {
	step := stepOf(at)
	if step == "" {
		done(session{}, errNotHeld)
		return
	}
	params := c.params(from, "")
	params.Meta.JetBrains = &jetBrainsMeta{}
	params.Meta.JetBrains.Air.Fork.Message = step
	c.open("session/fork", params, func(copied session, err error) {
		var refused *rpc.Error
		switch {
		case errors.As(err, &refused) && refused.Code == rpc.NoMethod, err == nil && copied.id == from:
			err = errNoFork
		case errors.As(err, &refused) && refused.Code == codeBadParams:
			c.logf("agy did not fork at %s: %v", step, err)
			err = errNotHeld
		}
		if err != nil {
			done(session{}, err)
			return
		}
		check := &replay{session: copied.id, step: step}
		c.replay = check
		c.open("session/load", c.params(copied.id, c.start.Launch.ForkNote), func(loaded session, err error) {
			c.replay = nil
			if err == nil {
				err = check.err()
			}
			done(loaded, err)
		})
	})
}

// replay is what agy's replay of the conversation session shows of its end, for a fork that must end at step.
type replay struct {
	session, step string
	// held is set once the step came, further once a message of the user's came after it, and last is agy's last message.
	held, further bool
	last          string
}

func (r *replay) see(u update) {
	switch u.Kind {
	case "user_message_chunk":
		r.further = r.held
	case "agent_message_chunk":
		if strings.TrimSpace(u.piece()) == "" {
			return
		}
		r.last = u.MessageID
		r.held = r.held || r.last == r.step
	}
}

func (r *replay) err() error {
	switch {
	case !r.held:
		return errNotHeld
	case r.further:
		return errNoFork
	case r.last != r.step:
		return errInTurn
	}
	return nil
}

// rewind goes on in a fork that ends before the message r names, or in a new conversation when there is nothing before
// it: agy cannot take a conversation back. The new one gets the model and the effort of the one before. Until all of it has worked the connection keeps the conversation it has.
func (c *connection) rewind(r agent.Rewind, done func(conversation string, err error)) {
	opened := func(s session, err error) {
		if err != nil {
			done("", err)
			return
		}
		c.configure(&s, c.session.model, c.session.effort, func(err error) {
			if err == nil && c.turnOpen() {
				err = agent.ErrEditDuringTurn
			}
			if err != nil {
				done("", err)
				return
			}
			c.moveTo(s)
			done(s.id, nil)
		})
	}
	switch {
	case c.turnOpen():
		done("", agent.ErrEditDuringTurn)
	case r.Unanswered > 0:
		done("", errUnanswered)
	case r.Reply == "":
		c.newSession(opened)
	default:
		c.fork(c.session.id, r.Reply, opened)
	}
}

// moveTo leaves the session for s. What the old one runs in the background ends, since agy would
// tell only the old one of it.
func (c *connection) moveTo(s session) {
	c.rpc.Notify("session/cancel", map[string]any{"sessionId": c.session.id})
	c.stopTasks()
	c.calls, c.wrote, c.split, c.session = nil, "", "", s
}
