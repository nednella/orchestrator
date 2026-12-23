// Package network tells the front end whether the app reaches the network, from the app's own
// calls: a call that got no answer means offline, and any answer, an error status too, means online.
package network

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/nednella/orchestrator/desktop/internal/run"
)

// Status is the payload of the network event.
type Status struct {
	Online bool `json:"online"`
}

// Watch emits the network event: at each call that got no answer, and at the first answer after one.
type Watch struct {
	emit    func(event string, payload any)
	mu      sync.Mutex
	offline bool
}

func New(emit func(event string, payload any)) *Watch {
	return &Watch{emit: emit}
}

// failed reports a call that got no answer. It emits each time, so a front end that started after
// the first failure still hears it.
func (w *Watch) failed() {
	w.mu.Lock()
	w.offline = true
	w.mu.Unlock()
	w.emit("network", Status{Online: false})
}

// answered reports a call that got an answer.
func (w *Watch) answered() {
	w.mu.Lock()
	was := w.offline
	w.offline = false
	w.mu.Unlock()
	if was {
		w.emit("network", Status{Online: true})
	}
}

// Runner reports each gh call, and each git command that talks to a remote.
func (w *Watch) Runner(r run.Runner) run.Runner {
	return func(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
		out, err := r(ctx, dir, name, args...)
		if name == "gh" || name == "git" && TalksToRemote(args) {
			w.report(err)
		}
		return out, err
	}
}

func (w *Watch) report(err error) {
	switch {
	case errors.Is(err, context.Canceled):
	case unanswered(err):
		w.failed()
	default:
		w.answered()
	}
}

// noAnswer are what gh and git print when they reach no server: gh's own DNS message, Go's errors, which the
// app's way to GitHub answers both with in a 502, and curl's and ssh's for git.
var noAnswer = []string{
	"error connecting to",
	"dial tcp",
	"i/o timeout",
	"tls handshake timeout",
	"connection reset by peer",
	"client connection lost",
	"could not resolve host",
	"failed to connect to",
	"connection timed out",
	"operation timed out",
	"network is unreachable",
	"connection refused",
}

func unanswered(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, s := range noAnswer {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

// TalksToRemote is whether the git command, after its options, is one that talks to a remote.
func TalksToRemote(args []string) bool {
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-C", "-c":
			i++
		case "fetch", "push", "ls-remote":
			return true
		default:
			if args[i] == "" || args[i][0] != '-' {
				return false
			}
		}
	}
	return false
}
