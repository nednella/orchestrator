package chat

import "github.com/nednella/orchestrator/internal/thread"

// The words of a mode event's Text and of the host's mode op, for every agent. They are Claude Code's own, which the
// logs held first.
const (
	modePlan        = "plan"
	modeDefault     = "default"
	modeAcceptEdits = "acceptEdits"
	modeBypass      = "bypassPermissions"
)

// ModeOf is the log's word for the access. A level it does not know is Supervised, never more.
func ModeOf(a thread.Access) string {
	switch a {
	case thread.Read:
		return modePlan
	case thread.Full:
		return modeBypass
	}
	return modeDefault
}

// AccessOfMode is the access the log's word gives, false for one orchestrator does not know.
func AccessOfMode(mode string) (thread.Access, bool) {
	switch mode {
	case modePlan:
		return thread.Read, true
	case modeDefault, modeAcceptEdits:
		return thread.Supervised, true
	case modeBypass:
		return thread.Full, true
	}
	return "", false
}
