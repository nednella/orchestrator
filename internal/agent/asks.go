package agent

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/nednella/orchestrator/internal/chat"
)

// Asks are the requests of an agent that wait on the owner's answer, oldest first. ApprovalID is the id of the approval
// the chat shows for one.
type Asks[A interface{ ApprovalID() string }] []A

// ApprovalID is the id of the approval for an agent's request about a call. An agent counts its requests anew in every
// process, so the id holds the call's too.
func ApprovalID(request json.RawMessage, call string) string {
	return strings.Trim(string(request), `"`) + "-" + call
}

// Take ends the wait of the ask with the approval id. It reports false when none waits, as after it was withdrawn.
func (a *Asks[A]) Take(id string) (ask A, ok bool) {
	i := slices.IndexFunc(*a, func(ask A) bool { return ask.ApprovalID() == id })
	if i < 0 {
		return ask, false
	}
	ask = (*a)[i]
	*a = slices.Delete(*a, i, i+1)
	return ask, true
}

// Withdraw ends the wait of the asks that match: refuse answers the agent, then the owner's approval goes.
func (a *Asks[A]) Withdraw(h Host, match func(A) bool, refuse func(A)) {
	*a = slices.DeleteFunc(*a, func(ask A) bool {
		if !match(ask) {
			return false
		}
		refuse(ask)
		h.Event(chat.Event{Kind: chat.KindCancel, ID: ask.ApprovalID()})
		return true
	})
}
