package codex

import (
	"errors"
	"strings"
)

var (
	errNotHeld    = errors.New("Codex's conversation does not hold this message")
	errUnfinished = errors.New("Codex never ended the turn of this reply, so a fork cannot start there")
)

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
