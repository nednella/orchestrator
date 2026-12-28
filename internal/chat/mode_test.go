package chat

import (
	"testing"

	"github.com/nednella/orchestrator/internal/thread"
)

func TestAccessOfModeUndoesModeOf(t *testing.T) {
	for _, a := range []thread.Access{thread.Read, thread.Supervised, thread.Full} {
		if got, ok := AccessOfMode(ModeOf(a)); !ok || got != a {
			t.Errorf("%s: AccessOfMode(%q) = %q, %v", a, ModeOf(a), got, ok)
		}
	}
	if got, ok := AccessOfMode("acceptEdits"); !ok || got != thread.Supervised {
		t.Errorf("acceptEdits = %q, %v, want Supervised", got, ok)
	}
	if got, ok := AccessOfMode("auto"); ok {
		t.Errorf("a mode orchestrator does not know gave %q", got)
	}
}
