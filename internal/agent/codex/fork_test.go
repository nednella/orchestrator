package codex

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/codex/codextest"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/host"
	"github.com/nednella/orchestrator/internal/prompts"
	"github.com/nednella/orchestrator/internal/thread"
	"github.com/nednella/orchestrator/internal/usage"
)

// forkedThread is the conversation that a test with a script forks.
const forkedThread = "11111111-1111-7111-8111-111111111111"

func TestAForkGoesOnInACopyThatEndsWithTheTurnOfTheReply(t *testing.T) {
	t.Parallel()
	launch, server := withServer(t, agent.Launch{Resume: forkedThread, ForkAt: "turn-7/msg-1", Model: "codex/gpt-6-luna", Access: thread.Supervised, Prompt: "Be brief.", ForkNote: "You are a fork."})
	r := start(t, launch, script(replied(1, "one"), replied(2, "two")))
	if _, init := r.untilKind(chat.KindInit); init.ID != codextest.Thread {
		t.Errorf("init = %+v, want the fork, which can be resumed at once", init)
	}
	for _, text := range []string{"hi", "again"} {
		r.send(text)
		r.untilKind(chat.KindTurnEnd)
	}
	forks := r.wrote("thread/fork", "thread/start", "thread/resume")
	if len(forks) != 1 {
		t.Fatalf("codex opened %q, want one fork", forks)
	}
	got := paramsOf(t, forks[0])
	config, _ := got["config"].(map[string]any)
	servers, _ := config["mcp_servers"].(map[string]any)
	if servers[server] == nil || config["allow_login_shell"] != false {
		t.Errorf("the config = %v, want the one of every thread", config)
	}
	delete(got, "config")
	delete(got, "cwd")
	want := map[string]any{
		"threadId": forkedThread, "lastTurnId": "turn-7", "excludeTurns": true, "model": "gpt-6-luna", "developerInstructions": "Be brief.\n\n" + prompts.CodexQuestions() + "\n\n" + prompts.CodexSandbox(),
		"approvalPolicy": "on-request", "approvalsReviewer": "user", "sandbox": "read-only",
	}
	if object(got) != object(want) {
		t.Errorf("thread/fork has %s, want %s", object(got), object(want))
	}
	// The conversation keeps the prompt of the thread it forks, which has neither text. Its subagents get the new one.
	same(t, "what codex gets", r.messages(), []string{"start " + prompts.CodexSandbox() + " You are a fork. hi", "start again"})
}

func TestAForkThatCodexCannotMakeEndsTheRunWithItsReason(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ at, refusal, want string }{
		"a turn with no end":    {"turn-1/msg", "lastTurnId 'turn-1' identifies an in-progress turn", errUnfinished.Error()},
		"no such turn":          {"turn-1/msg", "turn not found: turn-1", errNotHeld.Error()},
		"no such conversation":  {"turn-1/msg", "no rollout found for thread id x", errGone.Error()},
		"no reply of codex's":   {"11111111-0000-4000-8000-000000000000", "", errNotHeld.Error()},
		"anything else it says": {"turn-1/msg", "the disk is full", "Codex refused: the disk is full"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{Resume: forkedThread, ForkAt: tt.at}, nil, env("FAKE_CODEX_GATED=1", "FAKE_CODEX_REFUSES=thread/fork "+object(map[string]any{"code": -32600, "message": tt.refusal})))
			r.open()
			if lines, exit := r.untilKind(chat.KindExit); exit.Text != tt.want || len(lines) != 1 {
				t.Errorf("the run ended with %q, want %q", lines, tt.want)
			}
		})
	}
}

// converse is a run of a fake codex that keeps its conversations in home and answers by itself.
func converse(t *testing.T, home string, launch agent.Launch) *run {
	t.Helper()
	r := start(t, launch, nil, env("FAKE_CODEX_SCRIPT=", "CODEX_HOME="+home))
	r.untilKind(chat.KindMode)
	return r
}

// ask sends the text as a turn of its own and returns its id and codex's reply.
func (r *run) ask(text string) (id string, reply chat.Event) {
	r.t.Helper()
	id = r.send(text)
	r.until(func(e chat.Event) bool {
		if e.Kind == chat.KindMessage {
			reply = e
		}
		return e.Kind == chat.KindTurnEnd
	})
	return id, reply
}

func (r *run) holds(want string) {
	r.t.Helper()
	if _, reply := r.ask("what was said"); reply.Text != want {
		r.t.Errorf("the conversation holds %q, want %q", reply.Text, want)
	}
}

// logged are the events of the kind that the chat log has.
func (r *run) logged(kind chat.Kind) []chat.Event {
	r.t.Helper()
	events, err := chat.ReadLog(r.log, 0, kind)
	if err != nil {
		r.t.Fatal(err)
	}
	return events
}

func (r *run) edit(id, text string) {
	r.t.Helper()
	if got, err := host.Rewind(r.ctx(), r.socket, id, ""); err != nil || got != text {
		r.t.Fatalf("Rewind = %q, %v, want %q", got, err, text)
	}
}

func TestAForkLeavesAThreadThatWorksAsItIs(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	r := converse(t, home, agent.Launch{})
	_, one := r.ask("one")
	_, two := r.ask("two")
	r.send("keep working")
	_, working := r.untilKind(chat.KindMessage)
	source := r.logged(chat.KindInit)[1].ID
	if source == "" {
		t.Fatal("the source names no conversation")
	}
	for at, want := range map[string]string{one.UUID: "one", two.UUID: "one, two"} {
		fork := converse(t, home, agent.Launch{Resume: source, ForkAt: at})
		fork.holds(want)
	}
	refused := start(t, agent.Launch{Resume: source, ForkAt: working.UUID}, nil, env("FAKE_CODEX_GATED=1", "FAKE_CODEX_SCRIPT=", "CODEX_HOME="+home))
	refused.open()
	if _, exit := refused.untilKind(chat.KindExit); exit.Text != errUnfinished.Error() {
		t.Errorf("a fork at the turn that runs ends with %q", exit.Text)
	}
	r.interrupt()
	r.untilKind(chat.KindTurnEnd)
	r.holds("one, two, keep working")
}

func TestAForkThatSleepsBeforeItsFirstMessageWakes(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	r := converse(t, home, agent.Launch{})
	_, one := r.ask("one")
	fork := converse(t, home, agent.Launch{Resume: r.logged(chat.KindInit)[1].ID, ForkAt: one.UUID})
	converse(t, home, agent.Launch{Resume: fork.logged(chat.KindInit)[0].ID}).holds("one")
}

func TestAnEditTakesTheConversationBack(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		edited int
		holds  string
	}{"the first message": {0, "again"}, "a later one": {1, "one, again"}, "the last": {2, "one, two, again"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := converse(t, t.TempDir(), agent.Launch{})
			texts := []string{"one", "two", "three"}
			var ids []string
			for _, text := range texts {
				id, _ := r.ask(text)
				ids = append(ids, id)
			}
			r.edit(ids[tt.edited], texts[tt.edited])
			rewound := r.logged(chat.KindRewind)
			if len(rewound) != 1 || rewound[0].ID != ids[tt.edited] || rewound[0].Conversation != "" {
				t.Errorf("rewinds = %+v, want one that keeps the conversation", rewound)
			}
			r.ask("again")
			r.holds(tt.holds)
			if opened := r.wrote("thread/start", "thread/resume", "thread/fork"); len(opened) != 1 {
				t.Errorf("codex opened %q, want no second thread", opened)
			}
		})
	}
}

func TestAForkGoesBackIntoWhatItCopied(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	r := converse(t, home, agent.Launch{})
	r.ask("one")
	r.ask("two")
	_, three := r.ask("three")
	fork := converse(t, home, agent.Launch{Resume: r.logged(chat.KindInit)[1].ID, ForkAt: three.UUID})
	// The app copies the source's chat into the fork's log before its host starts, which this host has not read.
	fork.ask("four")
	fork.edit(fork.logged(chat.KindUser)[0].ID, "four")
	fork.holds("one, two, three")
	r.holds("one, two, three")
}

// held is one item of the turn in codex's list, a message when client is set.
func held(turn, kind, client, text string) map[string]any {
	return map[string]any{"turnId": turn, "item": map[string]any{"type": kind, "clientId": client, "content": []map[string]string{{"type": "text", "text": text}}}}
}

func page(next any, items ...map[string]any) string {
	return object(map[string]any{"data": items, "nextCursor": next})
}

// lookup is the client asking what the conversation holds, and codex answering with one page.
func lookup(id int, answer string) []string {
	return []string{asks(id, "thread/items/list", fmt.Sprintf(`{"threadId":%q,"sortDirection":"desc"}`, codextest.Thread)), answers(id, answer)}
}

func reverts(id, before int) string {
	return asks(id, "thread/revert", fmt.Sprintf(`{"threadId":%q,"beforeTurnId":"turn-%d"}`, codextest.Thread, before))
}

func TestAnEditFindsTheTurnThatTheMessageStarted(t *testing.T) {
	t.Parallel()
	const found, notFound = "turn-1", ""
	for name, tt := range map[string]struct {
		pages  func(m string) []string
		turn   string
		reason error
	}{
		"below more than one page": {func(m string) []string {
			return []string{page("next", held("turn-2", "agentMessage", "", "b")), page(nil, held("turn-2", "userMessage", "other", "b"), held("turn-1", "agentMessage", "", "a"), held("turn-1", "userMessage", m, "a"))}
		}, found, nil},
		"after another turn": {func(m string) []string {
			return []string{page(nil, held("turn-1", "userMessage", m, "a"), held("turn-0", "agentMessage", "", "z"))}
		}, found, nil},
		"after its turn made room for it": {func(m string) []string {
			return []string{page(nil, held("turn-1", "userMessage", m, "a"), held("turn-1", "contextCompaction", "", ""))}
		}, found, nil},
		"in a turn that another message started": {func(m string) []string {
			return []string{page(nil, held("turn-1", "userMessage", m, "a"), held("turn-1", "userMessage", "other", "b"))}
		}, notFound, errJoined},
		"in a turn of codex's own, on the next page": {func(m string) []string {
			return []string{page("next", held("turn-1", "userMessage", m, "a")), page(nil, held("turn-1", "agentMessage", "", "b"))}
		}, notFound, errJoined},
		"overtaken by a stop": {func(m string) []string {
			return []string{page(nil, held("turn-1", "userMessage", m, prompts.StoppedOver()), held("turn-0", "userMessage", m, "a"))}
		}, notFound, errJoined},
		"before a turn that a subagent outlived": {func(m string) []string {
			return []string{page(nil, held("turn-2", "userMessage", "other", "b"), held("turn-1", activityItem, "", ""), held("turn-2", activityItem, "", ""), held("turn-1", "agentMessage", "", "a"), held("turn-1", "userMessage", m, "a"), held("turn-0", activityItem, "", ""))}
		}, found, nil},
		"in a turn that another message started, with the end of an earlier subagent between": {func(m string) []string {
			return []string{page(nil, held("turn-1", "userMessage", m, "a"), held("turn-0", activityItem, "", ""), held("turn-1", "userMessage", "other", "b"))}
		}, notFound, errJoined},
		"nowhere": {func(string) []string {
			return []string{page(nil, held("turn-0", "userMessage", "other", "a"))}
		}, notFound, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			gone := name == "nowhere"
			steps := replied(1, "OK")
			next := 2
			for _, p := range tt.pages("u-1") {
				steps = append(steps, lookup(next, p)...)
				next++
			}
			if tt.turn != "" {
				steps = append(steps, reverts(next, 1), answers(next, `{}`))
			}
			r := start(t, agent.Launch{}, steps)
			id := r.send("a")
			r.untilKind(chat.KindTurnEnd)
			_, err := host.Rewind(r.ctx(), r.socket, id, "")
			if (err == nil) != (tt.reason == nil) || err != nil && !strings.HasSuffix(err.Error(), tt.reason.Error()) {
				t.Errorf("Rewind = %v, want %v", err, tt.reason)
			}
			if got := len(r.logged(chat.KindRewind)); (got == 1) != (tt.reason == nil) {
				t.Errorf("%d rewinds are logged", got)
			}
			if got := r.wrote("thread/revert"); (len(got) == 1) != (tt.turn != "") || gone && got != nil {
				t.Errorf("reverts = %q", got)
			}
		})
	}
}

// Codex refused the turn of the first message and holds one after it, which the chat would drop.
func TestAnEditOfAMessageThatCodexNeverTookIsRefused(t *testing.T) {
	t.Parallel()
	refused := func(n int) []string {
		return []string{asks(n, "turn/start", fmt.Sprintf(`{"clientUserMessageId":"u-%d"}`, n)), refuses(n, "busy")}
	}
	holds := page(nil, held("turn-2", "userMessage", "u-2", "b"))
	for name, tt := range map[string]struct {
		sent  int
		steps []string
	}{
		"the latest":           {2, script(refused(1), replied(2, "OK"), lookup(3, holds))},
		"one before a refusal": {3, script(refused(1), replied(2, "OK"), refused(3), lookup(4, holds))},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{}, tt.steps)
			for range tt.sent {
				r.send("a")
				r.untilKind(chat.KindTurnEnd)
			}
			if _, err := host.Rewind(r.ctx(), r.socket, r.logged(chat.KindUser)[0].ID, ""); err == nil || !strings.HasSuffix(err.Error(), errNotHeld.Error()) {
				t.Errorf("Rewind = %v, want %v", err, errNotHeld)
			}
			if got := r.logged(chat.KindRewind); len(got) > 0 {
				t.Errorf("rewinds = %+v", got)
			}
		})
	}
}

func TestAnEditBeforeCodexKeepsTheConversationTakesNothingBack(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, script(asks(1, "turn/start", `{"clientUserMessageId":"u-1"}`), refuses(1, "busy"), replied(2, "OK")))
	id := r.send("a")
	r.untilKind(chat.KindTurnEnd)
	r.edit(id, "a")
	r.send("b")
	r.untilLine("message OK")
}

// The reason of a denial opens a turn after the message's own, and codex may start one by itself.
func TestAnEditTakesBackTheTurnsAfterTheMessages(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, script(begins(1), says(1, "one"), ends(1, "completed"), started(2), says(2, "of its own"), ends(2, "completed"),
		lookup(2, page(nil, held("turn-2", "agentMessage", "", "own"), held("turn-2", "userMessage", "a-reason", "no"), held("turn-1", "agentMessage", "", "one"), held("turn-1", "userMessage", "u-1", "a"))),
		reverts(3, 1), answers(3, `{}`)))
	id := r.send("a")
	r.untilLine("message of its own")
	r.untilKind(chat.KindTurnEnd)
	r.edit(id, "a")
}

func TestAnEditWaitsForTheEndOfATurnOfCodexsOwn(t *testing.T) {
	t.Parallel()
	mine := page(nil, held("turn-1", "userMessage", "u-1", "a"))
	for name, steps := range map[string][]string{
		"that runs":                     script(started(2), logs("began"), gate, ends(2, "completed")),
		"that begins during the lookup": script(logs("began"), asks(2, "thread/items/list", `{}`), started(2), answers(2, mine), gate, ends(2, "completed")),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			next := 2
			if name != "that runs" {
				next = 3
			}
			r := start(t, agent.Launch{}, script(replied(1, "OK"), steps, logs("ended"), lookup(next, mine), reverts(next+1, 1), answers(next+1, `{}`)))
			id := r.send("a")
			r.untilKind(chat.KindTurnEnd)
			r.untilLogged("began")
			if _, err := host.Rewind(r.ctx(), r.socket, id, ""); err == nil || !strings.HasSuffix(err.Error(), agent.ErrEditDuringTurn.Error()) {
				t.Errorf("Rewind = %v, want %v", err, agent.ErrEditDuringTurn)
			}
			r.open()
			r.untilLogged("ended")
			r.edit(id, "a")
		})
	}
}

// The chat may show the edit only once codex says that it happened, and a message sent before would be lost with it.
func TestAnEditIsLoggedOnceCodexSaysSo(t *testing.T) {
	t.Parallel()
	mine := page(nil, held("turn-1", "userMessage", "u-1", "a"))
	r := start(t, agent.Launch{}, script(replied(1, "OK"), lookup(2, mine), reverts(3, 1), gate, answers(3, `{}`), replied(4, "Again")))
	id := r.send("a")
	r.untilKind(chat.KindTurnEnd)
	edited := make(chan error, 1)
	go func() {
		_, err := host.Rewind(r.ctx(), r.socket, id, "")
		edited <- err
	}()
	r.untilWrote("thread/revert", 1)
	if _, err := host.SendMessage(r.ctx(), r.socket, host.Message{Text: "too soon"}); !errors.Is(err, host.ErrRewinding) {
		t.Errorf("a message during the edit: %v", err)
	}
	if got := r.logged(chat.KindRewind); len(got) > 0 {
		t.Errorf("rewinds before codex's answer = %+v", got)
	}
	r.open()
	if err := <-edited; err != nil {
		t.Fatal(err)
	}
	r.send("b")
	r.untilLine("message Again")
}

func TestAnEditThatCodexRefusesLeavesTheConversationAsItWas(t *testing.T) {
	t.Parallel()
	mine := page(nil, held("turn-1", "userMessage", "u-1", "a"))
	for name, tt := range map[string]struct {
		steps []string
		want  string
	}{
		"the list":   {script(asks(2, "thread/items/list", `{}`), refuses(2, "no space left"), replied(3, "On")), "Codex refused: no space left"},
		"the revert": {script(lookup(2, mine), reverts(3, 1), refuses(3, "turn not found: turn-1"), replied(4, "On")), errNotHeld.Error()},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{}, script(replied(1, "OK"), tt.steps))
			id := r.send("a")
			r.untilKind(chat.KindTurnEnd)
			if _, err := host.Rewind(r.ctx(), r.socket, id, ""); err == nil || !strings.HasSuffix(err.Error(), tt.want) {
				t.Errorf("Rewind = %v, want %q", err, tt.want)
			}
			if got := r.logged(chat.KindRewind); len(got) > 0 {
				t.Errorf("rewinds = %+v", got)
			}
			r.send("b")
			r.untilLine("message On")
		})
	}
}

func TestAnEditWhoseTurnCodexDoesNotFindInTimeEndsCodex(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		then      string
		editLimit time.Duration
		want      error
	}{
		"no answer":  {gate, 100 * time.Millisecond, errEditLate},
		"codex ends": {`{"dir":"exit","code":1}`, 0, errEditEnded},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{}, script(replied(1, "OK"), asks(2, "thread/items/list", `{}`), tt.then), with(Provider{editLimit: tt.editLimit}))
			id := r.send("a")
			r.untilKind(chat.KindTurnEnd)
			if _, err := host.Rewind(r.ctx(), r.socket, id, ""); err == nil || !strings.HasSuffix(err.Error(), tt.want.Error()) {
				t.Errorf("Rewind = %v, want %v", err, tt.want)
			}
			r.untilKind(chat.KindExit)
			if got := r.logged(chat.KindRewind); len(got) > 0 {
				t.Errorf("rewinds = %+v", got)
			}
		})
	}
}

const brokenRevert = `{"code":-32603,"message":"error reloading thread after revert"}`

// Codex takes the turns back before it opens the conversation again, so an edit may have happened though codex did not
// say so. The chat must show what the conversation holds.
func TestAnEditThatCodexDoesNotConfirmIsCheckedInTheConversation(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		revert string
		// refused is the error of the edit, nil when it happened, and exit how the chat says that codex ended.
		refused error
		exit    string
	}{
		"broken, taken back":     {brokenRevert, nil, errEditDone.Error()},
		"broken, not taken back": {"keep " + brokenRevert, errEditBroke, errEditBroke.Error()},
		"ended, taken back":      {"exit", nil, "Codex ended by itself: exit status 1"},
		"ended, not taken back":  {"keep exit", errEditEnded, "Codex ended by itself: exit status 1"},
		"silent, taken back":     {"hang", nil, errEditDone.Error()},
		"silent, not taken back": {"keep hang", errEditLate, errEditLate.Error()},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			limits := Provider{}
			if strings.HasSuffix(tt.revert, "hang") {
				limits.editLimit = 2 * time.Second
			}
			r := start(t, agent.Launch{}, nil, env("FAKE_CODEX_SCRIPT=", "CODEX_HOME="+home, "FAKE_CODEX_REVERT="+tt.revert), with(limits))
			r.ask("one")
			two, _ := r.ask("two")
			_, err := host.Rewind(r.ctx(), r.socket, two, "")
			if tt.refused == nil && err != nil || tt.refused != nil && (err == nil || !strings.HasSuffix(err.Error(), tt.refused.Error())) {
				t.Errorf("Rewind = %v, want %v", err, tt.refused)
			}
			if _, exit := r.untilKind(chat.KindExit); exit.Text != tt.exit {
				t.Errorf("codex ended with %q, want %q", exit.Text, tt.exit)
			}
			rewound, holds := r.logged(chat.KindRewind), "one"
			if tt.refused != nil {
				holds = "one, two"
			}
			if (len(rewound) == 1) != (tt.refused == nil) {
				t.Errorf("rewinds = %+v", rewound)
			}
			converse(t, home, agent.Launch{Resume: r.logged(chat.KindInit)[1].ID}).holds(holds)
		})
	}
}

func TestAThreadThatSleepsDuringAnEditStillLogsIt(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, nil, env("FAKE_CODEX_SCRIPT=", "CODEX_HOME="+t.TempDir(), "FAKE_CODEX_REVERT=hang"))
	one, _ := r.ask("one")
	edited := make(chan struct{})
	go func() {
		defer close(edited)
		_, _ = host.Rewind(r.ctx(), r.socket, one, "")
	}()
	r.untilLogged("the revert hangs")
	r.sleep()
	<-edited
	r.untilKind(chat.KindExit)
	if got := r.logged(chat.KindRewind); len(got) != 1 {
		t.Errorf("rewinds = %+v, want one", got)
	}
}

// Nobody can say then what the conversation holds, so the owner reads what to do, and a second edit puts it right.
func TestAnEditThatCannotBeCheckedSaysToEditAgain(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	codex := filepath.Join(dir, "codex")
	if err := os.Symlink(os.Args[0], codex); err != nil {
		t.Fatal(err)
	}
	conversations := env("FAKE_CODEX_SCRIPT=", "CODEX_HOME="+dir)
	r := start(t, agent.Launch{}, nil, conversations, env("FAKE_CODEX_REVERT=exit"), func(c *host.Config) { c.Argv = append([]string{codex}, c.Argv[1:]...) })
	r.ask("one")
	two, _ := r.ask("two")
	if err := os.Remove(codex); err != nil {
		t.Fatal(err)
	}
	if _, err := host.Rewind(r.ctx(), r.socket, two, ""); err == nil || !strings.HasSuffix(err.Error(), errEditUnsure.Error()) {
		t.Errorf("Rewind = %v, want %v", err, errEditUnsure)
	}
	if _, exit := r.untilKind(chat.KindExit); exit.Text != errEditUnsure.Error() {
		t.Errorf("codex ended with %q", exit.Text)
	}
	again := start(t, agent.Launch{Resume: r.logged(chat.KindInit)[1].ID}, nil, conversations, func(c *host.Config) { c.Log = r.log })
	again.edit(two, "two")
	// The stream begins with the chat of the run before.
	again.untilKind(chat.KindRewind)
	again.holds("one")
}

func TestAnEditEndsWhatRunsInTheBackground(t *testing.T) {
	t.Parallel()
	mine := page(nil, held("turn-1", "userMessage", "u-1", "a"))
	r := start(t, agent.Launch{}, script(begins(1), runs(1, "c-1", "sleep 600"), ends(1, "completed"),
		lookup(2, mine), reverts(3, 1), answers(3, `{}`), ran(1, "c-1", "sleep 600", -1), replied(4, "OK")))
	id := r.send("a")
	r.untilKind(chat.KindTurnEnd)
	r.edit(id, "a")
	if _, end := r.untilKind(chat.KindTaskEnd); end.Stop != chat.TaskStopped || end.ID != "c-1" {
		t.Errorf("the task ended with %+v", end)
	}
	r.send("b")
	if lines := r.untilLine("message OK"); slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "task_end") }) {
		t.Errorf("the task ends twice:\n%s", strings.Join(lines, "\n"))
	}
}

// Codex refuses only once it has closed the conversation, which ends its commands.
func TestAnEditThatCodexRefusesEndsWhatRunsInTheBackground(t *testing.T) {
	t.Parallel()
	mine := page(nil, held("turn-1", "userMessage", "u-1", "a"))
	r := start(t, agent.Launch{}, script(begins(1), runs(1, "c-1", "sleep 600"), ends(1, "completed"),
		lookup(2, mine), reverts(3, 1), refuses(3, "thread x changed while it was being reverted")))
	id := r.send("a")
	r.untilKind(chat.KindTurnEnd)
	if _, err := host.Rewind(r.ctx(), r.socket, id, ""); err == nil {
		t.Error("the edit was not refused")
	}
	if ended := r.logged(chat.KindTaskEnd); len(ended) != 1 || ended[0].ID != "c-1" || ended[0].Stop != chat.TaskStopped {
		t.Errorf("task ends = %+v, want the one of the command", ended)
	}
}

// A stop left the reason of a denial for the next message, which is then edited. The chat still shows the denial.
func TestAnEditKeepsTheReasonOfAnEarlierDenial(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), waitsToRun(0, "c", "ls"), gets(0, no),
		asks(2, "turn/steer", `{"clientUserMessageId":"why"}`), asks(3, "turn/interrupt", `{}`), answers(3, `{}`), refuses(2, "the turn stops"), declined("c", "ls"), ends(1, "interrupted"),
		replied(4, "OK"),
		lookup(5, page(nil, held("turn-4", "userMessage", "u-4", "go on"), held("turn-1", "userMessage", "u-1", "go"))), reverts(6, 4), answers(6, `{}`),
		replied(7, "OK"), replied(8, "OK")))
	r.send("go")
	r.untilKind(chat.KindApproval)
	r.send("never run ls")
	r.untilWrote("turn/steer", 1)
	r.interrupt()
	r.untilKind(chat.KindTurnEnd)
	next, _ := r.ask("go on")
	r.edit(next, "go on")
	r.ask("go on, please")
	r.ask("thanks")
	got := r.messages()
	for i, want := range []bool{true, true, false} {
		if text := got[len(got)-3+i]; strings.Contains(text, "never run ls") != want {
			t.Errorf("codex gets %q, with the reason: %v", text, want)
		}
	}
}

func TestTheReasonOfADenialGoesAgainWhenCodexRefusesItsTurn(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), waitsToRun(0, "c", "ls"), gets(0, no),
		asks(2, "turn/steer", `{"clientUserMessageId":"why"}`), asks(3, "turn/interrupt", `{}`), answers(3, `{}`), refuses(2, "the turn stops"), declined("c", "ls"), ends(1, "interrupted"),
		asks(4, "turn/start", `{}`), refuses(4, "busy"),
		replied(5, "OK"), replied(6, "OK")))
	r.send("go")
	r.untilKind(chat.KindApproval)
	r.send("never run ls")
	r.untilWrote("turn/steer", 1)
	r.interrupt()
	r.untilKind(chat.KindTurnEnd)
	r.send("go on")
	if _, end := r.untilKind(chat.KindTurnEnd); !end.Error {
		t.Errorf("the refused turn ends with %+v", end)
	}
	r.endsIdle()
	r.ask("go on, please")
	r.ask("thanks")
	got := r.messages()
	for i, want := range []int{1, 1, 0} {
		if text := got[len(got)-3+i]; strings.Count(text, "never run ls") != want {
			t.Errorf("codex gets %q, with the reason %d times", text, want)
		}
	}
}

func TestTheModelIsToldAgainWhatAnEditTookBack(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	first := converse(t, home, agent.Launch{Access: thread.Read})
	one, _ := first.ask("one")
	first.edit(one, "one")
	first.ask("two")
	// The prompt of the conversation has the text, and an edit takes no prompt back.
	same(t, "what codex gets", first.messages(), []string{"start one", "start two"})

	r := converse(t, home, agent.Launch{Access: thread.Read, Resume: first.logged(chat.KindInit)[1].ID, ForkNote: "You are a fork."})
	notes := prompts.CodexSandbox() + " You are a fork. "
	three, _ := r.ask("three")
	r.ask("four")
	r.edit(three, "three")
	r.ask("five")
	r.ask("six")
	same(t, "what codex gets", r.messages(), []string{"start " + notes + "three", "start four", "start " + notes + "five", "start six"})
}

// used are the tokens that the turn counts.
func (r *run) used(text string) (tokens usage.Tokens) {
	r.t.Helper()
	r.send(text)
	r.until(func(e chat.Event) bool {
		if e.Kind == chat.KindUsage {
			var call usage.Tokens
			if err := json.Unmarshal(e.Input, &call); err != nil {
				r.t.Fatal(err)
			}
			tokens.Add(call)
		}
		return e.Kind == chat.KindTurnEnd
	})
	return tokens
}

// counts is codex telling what the conversation used, in all and in the latest call.
func counts(turn, total, last int) string {
	return tells("thread/tokenUsage/updated", fmt.Sprintf(`{"turnId":"turn-%d","tokenUsage":{"total":{"inputTokens":%d},"last":{"inputTokens":%d}}}`, turn, total, last))
}

const noQuota = `{"message":"no quota","codexErrorInfo":"usageLimitExceeded"}`

// After an edit codex counts on from the turn before, so the same work gives the same total again, and a turn that OpenAI
// refuses gives the total of that turn.
func TestTheTokensAfterAnEditAreItsOwn(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, script(
		begins(1), counts(1, 100, 100), ends(1, "completed"),
		begins(2), counts(2, 250, 150), ends(2, "completed"),
		lookup(3, page(nil, held("turn-2", "userMessage", "u-2", "b"), held("turn-1", "userMessage", "u-1", "a"))), reverts(4, 2), answers(4, `{}`),
		begins(5), counts(5, 100, 100), fails(5, noQuota),
		begins(6), counts(6, 250, 150), ends(6, "completed"),
	))
	for i, want := range []int64{100, 150, 0, 150} {
		if i == 2 {
			r.edit(r.logged(chat.KindUser)[1].ID, "again")
		}
		if got := r.used("again"); got.Input != want {
			t.Errorf("turn %d counts %+v, want %d", i+1, got, want)
		}
	}
}

// Codex does not say what a fork begins with, so the first count may be all of its source's.
func TestAForkDoesNotCountTheTokensOfItsSource(t *testing.T) {
	t.Parallel()
	next := script(begins(2), counts(2, 5700, 700), ends(2, "completed"))
	for name, tt := range map[string]struct {
		turn []string
		want int64
	}{
		"the plan refuses the first turn":  {script(counts(1, 5000, 900), fails(1, noQuota)), 0},
		"a gateway refuses the first turn": {script(counts(1, 5000, 900), fails(1, `{"message":"no budget","codexErrorInfo":"gatewaySpendLimitExceeded"}`)), 0},
		"the plan refuses the second call": {script(counts(1, 5000, 900), counts(1, 5000, 900), fails(1, noQuota)), 900},
		"one call":                         {script(counts(1, 5000, 900), ends(1, "completed")), 900},
		"two calls":                        {script(counts(1, 4900, 800), counts(1, 5000, 100), ends(1, "completed")), 900},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{Resume: forkedThread, ForkAt: "turn-7/msg-1"}, script(begins(1), tt.turn, next))
			for i, want := range []int64{tt.want, 700} {
				if got := r.used("hi"); got.Input != want {
					t.Errorf("turn %d counts %d, want %d", i+1, got.Input, want)
				}
			}
		})
	}
}

// This run knows only the totals of its own turns.
func TestAnEditToBeforeThisRunDoesNotCountEarlierTokens(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Resume: codextest.Thread}, script(
		tells("thread/tokenUsage/updated", `{"turnId":"turn-0","tokenUsage":{"total":{"inputTokens":5000},"last":{"inputTokens":900}}}`),
		begins(1), counts(1, 5100, 100), ends(1, "completed"),
		lookup(2, page(nil, held("turn-1", "userMessage", "u-1", "a"), held("turn-old", "userMessage", "o", "z"))), reverts(3, 1), answers(3, `{}`),
		begins(4), counts(4, 4100, 700), fails(4, noQuota)))
	if got := r.used("a"); got.Input != 100 {
		t.Errorf("turn 1 counts %d", got.Input)
	}
	r.edit(r.logged(chat.KindUser)[0].ID, "a")
	if got := r.used("b"); got.Input != 0 {
		t.Errorf("a turn that used nothing counts %d", got.Input)
	}
}

func TestAnEditOfAThreadThatOpensWaitsForIt(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	r := converse(t, home, agent.Launch{})
	r.ask("one")
	two, _ := r.ask("two")
	conversation, log := r.logged(chat.KindInit)[1].ID, readFile(t, r.log)
	for name, tt := range map[string]struct{ version, want string }{"opens": {"0.180.0", ""}, "does not open": {"0.1.0", errNotStarted.Error()}} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			earlier := filepath.Join(dir, "earlier.jsonl")
			if err := os.WriteFile(earlier, log, 0o600); err != nil {
				t.Fatal(err)
			}
			woken := start(t, agent.Launch{Resume: conversation}, nil, env("FAKE_CODEX_SCRIPT=", "CODEX_HOME="+home, "FAKE_CODEX_GATED=1", "FAKE_CODEX_VERSION="+tt.version), func(c *host.Config) { c.Log = earlier })
			edited := make(chan error, 1)
			go func() {
				_, err := host.Rewind(woken.ctx(), woken.socket, two, "")
				edited <- err
			}()
			for refused := error(nil); !errors.Is(refused, host.ErrRewinding); time.Sleep(time.Millisecond) {
				_, refused = host.PreviewRewind(woken.ctx(), woken.socket, two, "")
			}
			woken.open()
			if err := <-edited; (err == nil) != (tt.want == "") || err != nil && !strings.HasSuffix(err.Error(), tt.want) {
				t.Errorf("Rewind = %v, want %q", err, tt.want)
			}
		})
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
