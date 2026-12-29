package threads_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/nednella/orchestrator/desktop/internal/apptest"
	"github.com/nednella/orchestrator/desktop/threads"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/host"
	"github.com/nednella/orchestrator/internal/project"
	"github.com/nednella/orchestrator/internal/thread"
)

// counted is countedAs for an Antigravity thread.
func counted(t *testing.T, h *apptest.Harness, id string, tokens int64) {
	t.Helper()
	countedAs(t, h, id, neon, tokens)
}

// countedAs waits until the thread's row and the ledger have tokens, all of them with no price, and checks that the ledger
// has them as the model's.
func countedAs(t *testing.T, h *apptest.Harness, id, model string, tokens int64) {
	t.Helper()
	eventually(t, fmt.Sprintf("%d tokens on the row and in the ledger", tokens), func() bool {
		row, _ := h.Thread(id)
		led, err := h.Ledger(1, "")
		return err == nil && row.Tokens == tokens && led.Totals.Tokens == tokens
	})
	row, _ := h.Thread(id)
	led, _ := h.Ledger(1, "")
	if row.Cost != 0 || row.Unpriced != tokens || led.Totals.Cost != 0 || led.Totals.Unpriced != tokens {
		t.Errorf("row = %+v, totals = %+v: want no token with a price", row, led.Totals)
	}
	if models := led.Usage.ByModel; len(models) != 1 || models[0].Model != model || models[0].Effort != "low" || models[0].Tokens != tokens {
		t.Errorf("by model = %+v, want all of it as %s", models, model)
	}
}

func TestAnAntigravityThreadCountsItsTokensOnce(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startAgy(t, h, "hello", "full")
	counted(t, h, s.ID, 110)

	// The recorded session makes two model calls, 26,141 tokens by agy's own answer.
	if _, err := h.ChatSend(s.ID, "command"); err != nil {
		t.Fatal(err)
	}
	counted(t, h, s.ID, 110+26_141)

	if _, err := h.ChatSend(s.ID, "keep working"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the turn that goes on", func() bool { return stateOf(h, s.ID) == "working" })
	if err := h.ChatInterrupt(s.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the turn's end", func() bool { return turnEnds(h, s.ID) == 3 })

	sleep(t, h, s.ID)
	wake(t, h, s.ID)
	if _, err := h.ChatSend(s.ID, "again"); err != nil {
		t.Fatal(err)
	}
	said(t, h, s.ID, "You said: again")
	total := int64(110 + 26_141 + 11 + 110)
	counted(t, h, s.ID, total)

	h.App.Stop()
	_, socket := hostFiles(h, s.ID)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if _, err := host.SendMessage(ctx, socket, host.Message{Text: "while the app is closed"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the turn with no app", func() bool { return turnEnds(h, s.ID) == 5 })
	second := h.Restart(t)
	counted(t, second, s.ID, total+110)

	sleep(t, second, s.ID)
	second.App.Stop()
	counted(t, h.Restart(t), s.ID, total+110)
}

func TestTokensAreRecordedAtTheLevelAgyPicks(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	if _, err := h.NewThread("work", "hello", neon, "", "supervised"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the tokens at the level the session reports", func() bool {
		led, err := h.Ledger(1, "")
		return err == nil && len(led.Usage.ByModel) == 1 && led.Usage.ByModel[0].Effort == "high"
	})
}

func TestAForkAndAnEditCountWhatTheyUseThemselves(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startAgy(t, h, "one", "supervised")
	said(t, h, s.ID, "You said: one")
	reply := tell(t, h, s.ID, "two")
	counted(t, h, s.ID, 220)

	fork := forkAt(t, h, s.ID, reply.UUID)
	tell(t, h, fork.ID, "three")
	eventually(t, "the fork's own tokens on its row", func() bool {
		row, _ := h.Thread(fork.ID)
		return row.Tokens == 110
	})

	if _, err := h.RewindTo(s.ID, logged(t, h, s.ID, chat.KindUser)[1].ID, false); err != nil {
		t.Fatal(err)
	}
	tell(t, h, s.ID, "two again")
	eventually(t, "the tokens of the thread's three turns", func() bool {
		row, _ := h.Thread(s.ID)
		return row.Tokens == 330
	})
}

func TestAParentsRowSaysWhatOfItsChildrenHasNoPrice(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	parent := talked(t, h)
	child, err := h.Threads().CreateChild(context.Background(), threads.ChildOptions{Parent: parent.ID, Task: "keep working", Access: thread.Supervised, Where: threads.WhereFolder, Model: project.Model{Model: neon}})
	if err != nil {
		t.Fatal(err)
	}
	transcript := writtenTranscript(t)
	appendLines(t, transcript, assistantLine("msg_1", time.Now().Add(100*time.Millisecond), 1000, 100))
	h.Observe(t, parent.ID, "Stop", fmt.Sprintf(`{"transcript_path":%q}`, transcript))
	eventually(t, "the parent's own tokens", func() bool { row, _ := h.Thread(parent.ID); return row.Tokens >= 1100 })
	if err := h.ChatInterrupt(child.ID); err != nil {
		t.Fatal(err)
	}
	var tokens int64
	eventually(t, "the child's tokens on the parent's row", func() bool {
		own, _ := h.Thread(child.ID)
		row, _ := h.Thread(parent.ID)
		tokens = own.Tokens
		return own.Tokens > 0 && row.Tokens == 1100+own.Tokens
	})
	if row, _ := h.Thread(parent.ID); row.Cost != 0.006 || row.Unpriced != tokens {
		t.Errorf("the parent's row = %+v, want the cost of its own tokens and the child's %d with no price", row, tokens)
	}
}
