package codex

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/host"
	"github.com/nednella/orchestrator/internal/prompts"
	"github.com/nednella/orchestrator/internal/thread"
)

func TestMessagesDuringATurnJoinItOnceAndInOrder(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, recorded(t, "steer"))
	for _, text := range []string{"one", "two", "three"} {
		r.send(text)
	}
	lines, _ := r.untilKind(chat.KindTurnEnd)
	lines = slices.DeleteFunc(lines, func(l string) bool { return strings.HasPrefix(l, "queued") })
	same(t, "the turn", lines, []string{
		"user one",
		"message I’ll run the requested 12-second sleep, then reply.",
		`tool_use Bash {"command":"sleep 12"}`,
		"user two", "user three",
		"tool_result",
		"message alpha beta gamma",
		"turn_end",
	})
	same(t, "codex got", r.messages(), []string{"start one", "steer two", "steer three"})
	r.endsIdle()
}

// Codex answers no message until it holds the one before, so none may overtake another.
func TestAMessageWaitsForTheAnswerToTheOneBefore(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, script(
		begins(1), steers(2, 1, 2), gate, `{"dir":"none"}`, echoes(1, 2), answers(2, `{"turnId":"turn-1"}`),
		steers(3, 1, 3), answers(3, `{"turnId":"turn-1"}`), echoes(1, 3), ends(1, "completed")))
	r.send("one")
	r.send("two")
	r.untilWrote("turn/steer", 1)
	r.send("three")
	r.open()
	r.untilKind(chat.KindTurnEnd)
	same(t, "codex got", r.messages(), []string{"start one", "steer two", "steer three"})
}

func TestAMessageTooLateForItsTurnOpensTheNext(t *testing.T) {
	t.Parallel()
	next := script(asks(3, "turn/start", `{"clientUserMessageId":"u-2"}`), answers(3, `{"turn":{"id":"turn-2"}}`), started(2), echoes(2, 2), says(2, "Two"), ends(2, "completed"))
	for name, steps := range map[string][]string{
		"the turn ended first":     script(begins(1), says(1, "One"), steers(2, 1, 2), ends(1, "completed"), refuses(2, "no active turn to steer"), next),
		"the refusal came first":   script(begins(1), says(1, "One"), steers(2, 1, 2), refuses(2, "no active turn to steer"), ends(1, "completed"), next),
		"the answer came last":     script(begins(1), says(1, "One"), steers(2, 1, 2), ends(1, "completed"), answers(2, `{"turnId":"turn-1"}`), next),
		"the turn takes none":      script(begins(1), says(1, "One"), steers(2, 1, 2), refuses(2, "cannot steer a compact turn"), ends(1, "completed"), next),
		"codex took it and forgot": script(begins(1), says(1, "One"), steers(2, 1, 2), answers(2, `{"turnId":"turn-1"}`), fails(1, `{"message":"Gone"}`), next),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{}, steps)
			r.send("one")
			r.untilLine("message One")
			r.send("two")
			lines, _ := r.untilKind(chat.KindTurnEnd)
			if slices.Contains(lines, "user two") {
				t.Errorf("the first turn has the second message: %q", lines)
			}
			lines, _ = r.untilKind(chat.KindTurnEnd)
			same(t, "the next turn", lines, []string{"user two", "message Two", "turn_end"})
			same(t, "codex got", r.messages(), []string{"start one", "steer two", "start two"})
			r.endsIdle()
		})
	}
}

const redDot = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

func writeImage(t *testing.T) (file string) {
	t.Helper()
	png, err := base64.StdEncoding.DecodeString(redDot)
	if err != nil {
		t.Fatal(err)
	}
	file = filepath.Join(t.TempDir(), "a.png")
	if err := os.WriteFile(file, png, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestAnImageGoesBeforeItsText(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, replied(1, "Red"))
	if _, err := host.SendMessage(r.ctx(), r.socket, host.Message{Text: "which colour?", Files: []string{writeImage(t)}}); err != nil {
		t.Fatal(err)
	}
	r.untilKind(chat.KindTurnEnd)
	same(t, "codex got", r.messages(), []string{"start data:image/png;base64," + redDot + " which colour?"})
}

func TestAStopEndsTheCommandOfTheTurn(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, script(recorded(t, "stop"), asks(9, "turn/start", `{}`), answers(9, `{"turn":{"id":"turn-2"}}`), says(2, "Two"), ends(2, "completed")))
	r.send("one")
	r.untilKind(chat.KindToolUse)
	r.interrupt()
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the stop", lines, []string{"interrupt", "tool_result Stopped failed", "turn_end failed"})
	r.endsIdle()
	r.send("two")
	lines, _ = r.untilKind(chat.KindTurnEnd)
	same(t, "the next turn", lines, []string{"user two", "message Two", "turn_end"})
}

func TestACommandCodexDoesNotStopIsNamed(t *testing.T) {
	t.Parallel()
	sentence := "Codex did not stop this command, which may still run"
	for name, tt := range map[string]struct {
		steps []string
		p     Provider
	}{
		"a refusal": {script(terminates(3, "p-c"), refuses(3, "thread/backgroundTerminals/terminate requires experimentalApi capability")), Provider{}},
		"no answer": {script(terminates(3, "p-c")), Provider{stopLimit: 500 * time.Millisecond}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{}, script(begins(1), runs(1, "c", "sleep 9"), interrupted(2, 1), tt.steps, gate, ran(1, "c", "sleep 9", 0)), with(tt.p))
			r.send("one")
			r.untilKind(chat.KindToolUse)
			r.interrupt()
			lines, _ := r.untilKind(chat.KindNote)
			same(t, "the stop", lines, []string{"interrupt", "tool_result " + sentence + " failed", "task_start local_bash sleep 9", "turn_end failed", "note " + sentence + ": `sleep 9`"})
			r.endsIdle()
			r.open()
			same(t, "its end", r.untilLine("task_end"), []string{"task_end"})
			r.endsIdle()
		})
	}
}

// Codex tells no end of a process that it does not know, so the command must not stay open as a shell.
func TestACommandWithNoProcessIsNoShell(t *testing.T) {
	t.Parallel()
	const sentence = "Codex did not stop this command, which may still run"
	unnamed := itemStarts(1, `{"type":"commandExecution","id":"c","command":"/bin/zsh -c 'sleep 9'","processId":null}`)
	for name, tt := range map[string]struct {
		steps  []string
		result string
		note   string
	}{
		"codex does not know it": {script(runs(1, "c", "sleep 9"), interrupted(2, 1), terminates(3, "p-c"), answers(3, `{"terminated":false}`)), sentence, sentence + ": `sleep 9`"},
		"codex never named it":   {script(unnamed, interrupted(2, 1), lists(3), answers(3, `{"data":[],"nextCursor":null}`)), "Stopped", ""},
		"codex names none":       {script(unnamed, interrupted(2, 1), lists(3), refuses(3, "no")), sentence, sentence + ": `sleep 9`"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{}, script(begins(1), tt.steps, gate, ran(1, "c", "sleep 9", 0), replied(4, "Four")))
			r.send("one")
			r.untilKind(chat.KindToolUse)
			r.interrupt()
			want := []string{"interrupt", "tool_result " + tt.result + " failed", "turn_end failed"}
			last := chat.KindTurnEnd
			if tt.note != "" {
				want, last = append(want, "note "+tt.note), chat.KindNote
			}
			lines, _ := r.untilKind(last)
			same(t, "the stop", lines, want)
			r.endsIdle()
			r.open()
			r.send("four")
			lines, _ = r.untilKind(chat.KindTurnEnd)
			same(t, "the next turn", lines, []string{"user four", "message Four", "turn_end"})
		})
	}
}

func TestEachShellGetsItsEnd(t *testing.T) {
	t.Parallel()
	serves := script(begins(1), runs(1, "c", "serve"))
	for name, tt := range map[string]struct {
		steps []string
		stop  bool
		want  string
	}{
		"it ends after its turn":      {script(serves, ends(1, "completed"), gate, ran(1, "c", "serve", 0)), false, "task_end"},
		"it ends after a failed turn": {script(serves, fails(1, `{"message":"Gone"}`), gate, ran(1, "c", "serve", 0)), false, "task_end"},
		"it ends after a stop":        {script(serves, interrupted(2, 1), terminates(3, "p-c"), refuses(3, "no"), gate, ran(1, "c", "serve", 0)), true, "task_end"},
		"codex no longer knows it":    {script(serves, interrupted(2, 1), terminates(3, "p-c"), gate, answers(3, `{"terminated":false}`)), true, "task_end Codex no longer knows this command failed"},
		"codex ends":                  {script(serves, ends(1, "completed"), gate, `{"dir":"exit","code":0}`), false, "task_end failed stopped"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{}, tt.steps, with(Provider{stopLimit: time.Second}))
			r.send("one")
			r.untilKind(chat.KindToolUse)
			if tt.stop {
				r.interrupt()
			}
			_, began := r.untilKind(chat.KindTaskStart)
			r.untilKind(chat.KindTurnEnd)
			r.open()
			lines, end := r.untilKind(chat.KindTaskEnd)
			if got := lines[len(lines)-1]; got != tt.want || end.ID != began.ID {
				t.Errorf("the end = %q of %q, want %q of %q", got, end.ID, tt.want, began.ID)
			}
		})
	}
}

func TestAStopOfATurnThatJustCompletedIsAStop(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, script(begins(1), asks(2, "turn/interrupt", `{}`), ends(1, "completed"), refuses(2, "no active turn to interrupt"), replied(3, "Three")))
	r.send("one")
	r.untilWrote("turn/start", 1)
	r.interrupt()
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the stop", lines, []string{"user one", "interrupt", "turn_end failed"})
	r.send("three")
	r.untilLine("message Three")
}

// Codex names no process for a command that needed an approval, until the command ends.
func TestAStopEndsACommandTheOwnerAllowed(t *testing.T) {
	t.Parallel()
	const (
		stopped = "tool_result Stopped failed"
		running = "tool_result Codex did not stop this command, which may still run failed"
	)
	listed := answers(4, `{"data":[{"itemId":"old","processId":"p-old"},{"itemId":"c","processId":"p-c"}],"nextCursor":null}`)
	for name, tt := range map[string]struct {
		steps []string
		p     Provider
		want  string
	}{
		"it runs":       {script(listed, terminates(5, "p-c"), answers(5, `{"terminated":true}`)), Provider{}, stopped},
		"it runs still": {script(listed, terminates(5, "p-c"), refuses(5, "no")), Provider{}, running},
		"it has ended":  {script(answers(4, `{"data":[{"itemId":"old","processId":"p-old"}],"nextCursor":null}`)), Provider{}, stopped},
		"a refusal":     {script(refuses(4, "thread/backgroundTerminals/list requires experimentalApi capability")), Provider{}, running},
		"no answer":     {nil, Provider{stopLimit: 500 * time.Millisecond}, running},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), waitsToRun(0, "c", "sleep 9"), gets(0, yes), says(1, "Runs"), interrupted(3, 1), lists(4), tt.steps), with(tt.p))
			r.send("one")
			_, asked := r.untilKind(chat.KindApproval)
			r.answer(asked.ID, true, "")
			r.untilLine("message Runs")
			r.interrupt()
			lines, _ := r.untilKind(chat.KindTurnEnd)
			if !slices.Contains(lines, tt.want) {
				t.Errorf("the stop = %q, want %q", lines, tt.want)
			}
			if tt.want == running {
				lines, _ = r.untilKind(chat.KindNote)
				same(t, "the note", lines, []string{"note Codex did not stop this command, which may still run: `sleep 9`"})
			}
			r.endsIdle()
		})
	}
}

func TestAStopLeavesAnAllowedCommandOfAnEarlierTurn(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(
		begins(1), waitsToRun(0, "c", "serve"), gets(0, yes), ends(1, "completed"), begins(2), says(2, "Two"), interrupted(3, 2)))
	r.send("one")
	_, asked := r.untilKind(chat.KindApproval)
	r.answer(asked.ID, true, "")
	r.untilKind(chat.KindTurnEnd)
	r.send("two")
	r.untilLine("message Two")
	r.interrupt()
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the stop", lines, []string{"interrupt", "turn_end failed"})
	r.endsIdle()
}

func TestACommandThatOutlivesItsTurnGoesOn(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, script(
		begins(1), runs(1, "server", "serve"), says(1, "Runs"), ends(1, "completed"),
		begins(2), runs(2, "long", "sleep 9"), interrupted(3, 2), terminates(4, "p-long"), answers(4, `{"terminated":true}`),
		gate, ran(1, "server", "serve", 1)))
	r.send("one")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the first turn", lines, []string{"user one", `tool_use Bash {"command":"serve"}`, "message Runs", "tool_result Still runs in the background", "task_start local_bash serve", "turn_end"})
	r.endsIdle()
	r.send("two")
	r.untilKind(chat.KindToolUse)
	r.interrupt()
	lines, _ = r.untilKind(chat.KindTurnEnd)
	same(t, "the stop", lines, []string{"interrupt", "tool_result Stopped failed", "turn_end failed"})
	if got := r.wrote("thread/backgroundTerminals/terminate"); len(got) != 1 {
		t.Errorf("a stop ended %q", got)
	}
	// A result with no turn open would show the thread as working.
	r.open()
	lines, _ = r.untilKind(chat.KindTaskEnd)
	same(t, "the end of the server", lines, []string{"task_end Exit code 1 failed"})
	r.endsIdle()
}

func TestAMessageCodexHadNotTakenInAtAStopHasTheNextTurn(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, script(
		recorded(t, "late"), terminates(10, "48410"), answers(10, `{"terminated":true}`),
		asks(11, "turn/start", `{"clientUserMessageId":"u-5"}`), answers(11, `{"turn":{"id":"turn-2"}}`), started(2), echoes(2, 5),
		steers(12, 2, 6), answers(12, `{"turnId":"turn-2"}`), echoes(2, 6), says(2, "Both"), ends(2, "completed")))
	r.send("one")
	r.untilKind(chat.KindToolUse)
	r.send("two")
	r.untilWrote("turn/steer", 1)
	r.interrupt()
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the stop", lines, []string{"queued two", "interrupt", "tool_result Stopped failed", "turn_end failed"})
	r.send("three")
	lines, _ = r.untilKind(chat.KindTurnEnd)
	lines = slices.DeleteFunc(lines, func(l string) bool { return l == "queued three" })
	same(t, "the next turn", lines, []string{"user two", "user three", "message Both", "turn_end"})
	same(t, "codex got", r.messages(), []string{"start one", "steer two", "start two", "steer three"})
	r.endsIdle()
}

func TestAStopBeforeCodexNamesTheTurnWaitsForItsName(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, script(asks(1, "turn/start", `{}`), gate, `{"dir":"none"}`, answers(1, `{"turn":{"id":"turn-1"}}`), started(1), interrupted(2, 1)))
	r.send("one")
	r.untilWrote("turn/start", 1)
	r.interrupt()
	r.open()
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the turn", lines, []string{"user one", "interrupt", "turn_end failed"})
	r.endsIdle()
}

// Codex names a turn before it can stop it.
func TestAStopThatCodexRefusesIsSentAgain(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, script(begins(1), asks(2, "turn/interrupt", `{"turnId":"turn-1"}`), refuses(2, "no active turn to interrupt"), interrupted(3, 1)))
	r.send("one")
	r.untilWrote("turn/start", 1)
	r.interrupt()
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the stop", lines, []string{"user one", "interrupt", "turn_end failed"})
	r.endsIdle()
}

func TestAStopBeforeTheThreadIsOpenTakesTheMessageBack(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, replied(1, "Three"), env("FAKE_CODEX_GATED=1"))
	r.send("one")
	r.send("two")
	r.interrupt()
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the first stop", lines, []string{"user one", "queued two", "interrupt", "turn_end failed"})
	r.interrupt()
	lines, _ = r.untilKind(chat.KindUnsent)
	same(t, "the second stop", lines, []string{"interrupt", "unsent two"})
	r.send("three")
	r.open()
	r.untilKind(chat.KindTurnEnd)
	same(t, "codex got", r.messages(), []string{"start three"})
	r.endsIdle()
}

// lateStop holds the owner's stop back from the connection until the chat shows what seen names, as when codex writes
// just after the host logged the stop.
type lateStop struct {
	agent.Connector
	seen string
	run  chan *run
}

type lateStopConnection struct {
	agent.Connection
	stop *lateStop
}

func (s *lateStop) Connect(ctx context.Context, start agent.Start, h agent.Host) (agent.Connection, error) {
	c, err := s.Connector.Connect(ctx, start, h)
	return lateStopConnection{c, s}, err
}

func (c lateStopConnection) Interrupt(queued []string) error {
	r := <-c.stop.run
	r.open()
	for ctx := r.ctx(); ctx.Err() == nil && !strings.Contains(r.echo.String(), c.stop.seen); {
		time.Sleep(time.Millisecond)
	}
	return c.Connection.Interrupt(queued)
}

func TestAStopEndsOnlyTheTurnItWasFor(t *testing.T) {
	t.Parallel()
	joining := script(begins(1), says(1, "One"), steers(2, 1, 2), answers(2, `{"turnId":"turn-1"}`), gate)
	next := func(id int) []string {
		return script(asks(id, "turn/start", `{"clientUserMessageId":"u-2"}`), answers(id, `{"turn":{"id":"turn-2"}}`), started(2), echoes(2, 2), says(2, "Two"), ends(2, "completed"))
	}
	for name, tt := range map[string]struct {
		steps   []string
		sendNow bool
		ended   string
		got     []string
	}{
		// The message joins the stopped turn: codex has its words, so the next turn only points at them.
		"a message joins after the stop":     {script(joining, echoes(1, 2), interrupted(3, 1), next(4)), false, "turn_end failed", []string{"start one", "steer two", "start " + prompts.StoppedOver()}},
		"a message joins after its Send now": {script(joining, echoes(1, 2), interrupted(3, 1), next(4)), true, "turn_end failed", []string{"start one", "steer two", "start " + prompts.StoppedOver()}},
		"the turn ends before the stop":      {script(joining, ends(1, "completed"), next(4)), false, "turn_end", []string{"start one", "steer two", "start two"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			late := &lateStop{Connector: Provider{}, seen: "you: two", run: make(chan *run, 1)}
			r := start(t, agent.Launch{}, tt.steps, with(late))
			late.run <- r
			r.send("one")
			r.untilLine("message One")
			two := r.send("two")
			r.untilWrote("turn/steer", 1)
			if !tt.sendNow {
				r.interrupt()
			} else if err := host.SendNow(r.ctx(), r.socket, two); err != nil {
				t.Fatal(err)
			}
			lines, _ := r.untilKind(chat.KindTurnEnd)
			if got := lines[len(lines)-1]; got != tt.ended || slices.Contains(lines, "user two") {
				t.Errorf("the stopped turn = %q, want it to end with %q and without two", lines, tt.ended)
			}
			lines, _ = r.untilKind(chat.KindTurnEnd)
			same(t, "the next turn", lines, []string{"user two", "message Two", "turn_end"})
			same(t, "codex got", r.messages(), tt.got)
			r.endsIdle()
		})
	}
}

func TestACodexThatDoesNotStopIsEnded(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, script(begins(1), says(1, "One")), with(Provider{stopLimit: 300 * time.Millisecond}))
	r.send("one")
	r.untilLine("message One")
	r.send("two")
	r.interrupt()
	lines, _ := r.untilKind(chat.KindExit)
	same(t, "the end", lines, []string{"queued two", "interrupt", "turn_end failed", "unsent two", "exit Codex did not stop its turn, so orchestrator ended it: your next message starts it again failed"})
}

// The end of the turn may still come from a codex that orchestrator ends, which then reads no message.
func TestACodexThatIsBeingEndedGetsNoMessage(t *testing.T) {
	t.Parallel()
	for name, stopLimit := range map[string]time.Duration{"it did not stop in time": 300 * time.Millisecond, "the thread sleeps": 0} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx, sleep := context.WithCancel(context.Background())
			defer sleep()
			r := start(t, agent.Launch{}, script(begins(1), says(1, "One"), steers(2, 1, 2), answers(2, `{"turnId":"turn-1"}`)), env("FAKE_CODEX_LAST="+ends(1, "interrupted")),
				with(sleeps{Provider{stopLimit: stopLimit}, ctx}))
			r.send("one")
			r.untilLine("message One")
			r.send("two")
			r.interrupt()
			r.untilWrote("turn/interrupt", 1)
			if stopLimit == 0 {
				sleep()
			}
			lines, _ := r.untilKind(chat.KindExit)
			if slices.Contains(lines, "user two") || !slices.Contains(lines, "unsent two") {
				t.Errorf("the end = %q, want two unsent", lines)
			}
		})
	}
}

// sleeps ends codex once ctx is over, as the host does when the thread goes to sleep.
type sleeps struct {
	agent.Connector
	ctx context.Context
}

func (s sleeps) Connect(ctx context.Context, start agent.Start, h agent.Host) (agent.Connection, error) {
	ctx, cancel := context.WithCancel(ctx)
	context.AfterFunc(s.ctx, cancel)
	return s.Connector.Connect(ctx, start, h)
}

func TestAFailedTurnSaysWhy(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		steps []string
		want  string
	}{
		"a plan limit":       {script(begins(1), fails(1, `{"message":"You've hit your usage limit. Try again at 5:00 PM.","codexErrorInfo":"usageLimitExceeded"}`)), "You've hit your usage limit. Try again at 5:00 PM."},
		"signed out":         {script(begins(1), fails(1, `{"message":"401","codexErrorInfo":"unauthorized"}`)), errSignedOut.Error()},
		"an answer of 401":   {script(begins(1), fails(1, `{"message":"x","codexErrorInfo":{"responseStreamConnectionFailed":{"httpStatusCode":401}}}`)), errSignedOut.Error()},
		"an earlier error":   {script(begins(1), tells("error", `{"turnId":"turn-1","willRetry":false,"error":{"message":"Too long"}}`), ends(1, "failed")), "Too long"},
		"no reason":          {script(begins(1), tells("error", `{"turnId":"turn-1","willRetry":true,"error":{"message":"Again"}}`), ends(1, "failed")), "Codex ended the turn with an error and gave no reason"},
		"a stop of codex's":  {script(begins(1), ends(1, "interrupted")), "Codex stopped the turn"},
		"a refused start":    {script(asks(1, "turn/start", `{}`), refuses(1, "input is too large")), "Codex refused: input is too large"},
		"an end that raced":  {script(asks(1, "turn/start", `{}`), started(1), fails(1, `{"message":"Early"}`), answers(1, `{"turn":{"id":"turn-1"}}`)), "Early"},
		"a second codex":     {script(asks(1, "turn/start", `{}`), refuses(1, "thread x already has an active writer")), errInUse.Error()},
		"a new kind of info": {script(begins(1), fails(1, `{"message":"New","codexErrorInfo":{"new":{"a":[1]},"b":2}}`)), "New"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{}, script(tt.steps, replied(2, "OK")))
			r.send("one")
			lines, _ := r.untilKind(chat.KindTurnEnd)
			same(t, "the turn", lines, []string{"user one", "turn_end " + tt.want + " failed"})
			r.endsIdle()
			r.send("two")
			lines, _ = r.untilKind(chat.KindTurnEnd)
			same(t, "the next turn", lines, []string{"user two", "message OK", "turn_end"})
		})
	}
}

func TestACodexThatEndsInATurnLeavesNothingOpen(t *testing.T) {
	t.Parallel()
	delta := tells("item/agentMessage/delta", `{"turnId":"turn-1","itemId":"m","delta":"Half"}`)
	r := start(t, agent.Launch{}, script(begins(1), delta, runs(1, "c", "sleep 9"), steers(2, 1, 2), `{"dir":"exit","code":2}`))
	r.send("one")
	r.untilKind(chat.KindToolUse)
	r.send("two")
	lines, _ := r.untilKind(chat.KindExit)
	same(t, "the end", lines, []string{
		"queued two", "message Half", "tool_result Codex ended before this did failed", "turn_end Codex ended before the turn did failed", "unsent two",
		"exit Codex ended by itself: exit status 2 failed",
	})
}

func TestAMessageCodexNeverTookIsToBeSentAgain(t *testing.T) {
	t.Parallel()
	exits := `{"dir":"exit","code":2}`
	for name, steps := range map[string][]string{
		"no answer": script(logs("ready"), asks(2, "turn/start", `{}`), exits),
		"codex ran a turn of its own": script(tells("turn/started", `{"turn":{"id":"own"}}`), logs("ready"),
			asks(2, "turn/steer", `{"expectedTurnId":"own"}`), refuses(2, "no active turn to steer"), exits),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{}, script(replied(1, "One"), steps))
			r.send("one")
			r.untilKind(chat.KindTurnEnd)
			r.untilLogged("ready")
			r.send("two")
			lines, _ := r.untilKind(chat.KindExit)
			same(t, "the end", lines, []string{"user two", "turn_end Codex ended before it took the message: send it again failed", "exit Codex ended by itself: exit status 2 failed"})
		})
	}
}

// Codex may start a turn of its own and end it with nothing shown, which is no turn of the chat's.
func TestATurnOfCodexsOwnIsNotTheMessages(t *testing.T) {
	t.Parallel()
	spoke := tells("item/completed", `{"turnId":"own","item":{"type":"agentMessage","id":"m","text":"By myself"}}`)
	over := func(status string) string {
		return tells("turn/completed", fmt.Sprintf(`{"turn":{"id":"own","status":%q}}`, status))
	}
	late := script(asks(2, "turn/steer", `{"expectedTurnId":"own","clientUserMessageId":"u-2"}`), refuses(2, "no active turn to steer"))
	two := script(asks(3, "turn/start", `{"clientUserMessageId":"u-2"}`), answers(3, `{"turn":{"id":"turn-2"}}`), started(2), echoes(2, 2), says(2, "Two"), ends(2, "completed"))
	for name, tt := range map[string]struct {
		steps []string
		stop  bool
		want  []string
	}{
		"no message came":     {script(over("completed"), logs("ready"), two), false, []string{"user two", "message Two", "turn_end"}},
		"a message came late": {script(logs("ready"), late, over("completed"), two), false, []string{"user two", "message Two", "turn_end"}},
		"it spoke after the message": {script(logs("ready"), late, spoke, over("completed"), two), false,
			[]string{"user two", "message By myself", "message Two", "turn_end"}},
		"it takes the message in": {script(logs("ready"), asks(2, "turn/steer", `{"clientUserMessageId":"u-2"}`), answers(2, `{"turnId":"own"}`),
			tells("item/started", `{"turnId":"own","item":{"type":"userMessage","id":"i","clientId":"u-2"}}`), over("completed")), false,
			[]string{"user two", "turn_end"}},
		"a stop takes the message back": {script(logs("ready"), late, asks(3, "turn/interrupt", `{"turnId":"own"}`), answers(3, `{}`), over("interrupted")), true,
			[]string{"user two", "interrupt", "turn_end failed"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{}, script(replied(1, "One"), tells("turn/started", `{"turn":{"id":"own"}}`), tt.steps))
			r.send("one")
			r.untilKind(chat.KindTurnEnd)
			r.untilLogged("ready")
			r.send("two")
			if tt.stop {
				r.untilWrote("turn/steer", 1)
				r.interrupt()
			}
			lines, _ := r.untilKind(chat.KindTurnEnd)
			same(t, "the turn", lines, tt.want)
			r.endsIdle()
		})
	}
}

// Codex starts a turn of its own for work that waits, which may come just before the client's.
func TestATurnOfCodexsOwn(t *testing.T) {
	t.Parallel()
	own := tells("turn/started", `{"turn":{"id":"own"}}`)
	spoke := tells("item/completed", `{"turnId":"own","item":{"type":"agentMessage","id":"m","text":"By myself"}}`)
	over := tells("turn/completed", `{"turn":{"id":"own","status":"completed"}}`)
	t.Run("takes a message in", func(t *testing.T) {
		t.Parallel()
		r := start(t, agent.Launch{}, script(replied(1, "OK"), own, spoke,
			asks(2, "turn/steer", `{"expectedTurnId":"own"}`), answers(2, `{"turnId":"own"}`), over))
		r.send("one")
		r.untilKind(chat.KindTurnEnd)
		r.untilLine("message By myself")
		r.send("two")
		r.untilKind(chat.KindTurnEnd)
	})
	t.Run("does not end the client's", func(t *testing.T) {
		t.Parallel()
		r := start(t, agent.Launch{}, script(asks(1, "turn/start", `{"clientUserMessageId":"u-1"}`), own, spoke, over, answers(1, `{"turn":{"id":"turn-1"}}`), started(1), echoes(1, 1), says(1, "OK"), ends(1, "completed")))
		r.send("one")
		lines, _ := r.untilKind(chat.KindTurnEnd)
		same(t, "the turn", lines, []string{"user one", "message By myself", "message OK", "turn_end"})
		r.endsIdle()
	})
}

func TestAnEndedTurnShowsNothingMore(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, script(replied(1, "One"), says(1, "Late"), begins(2), says(1, "Later"), says(2, "Two"), ends(2, "completed")))
	r.send("one")
	r.untilKind(chat.KindTurnEnd)
	r.send("two")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the next turn", lines, []string{"user two", "message Two", "turn_end"})
}

func TestAnotherThreadsEventsAreNotThisOnes(t *testing.T) {
	t.Parallel()
	of := func(method, params string) string {
		return fmt.Sprintf(`{"dir":"in","msg":{"method":%q,"params":{"threadId":"other",%s}}`, method, params[1:])
	}
	r := start(t, agent.Launch{}, script(begins(1),
		of("item/completed", `{"turnId":"turn-1","item":{"type":"agentMessage","id":"m","text":"Not mine"}}`),
		of("turn/completed", `{"turn":{"id":"turn-1","status":"completed"}}`),
		says(1, "Mine"), ends(1, "completed")))
	r.send("one")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the turn", lines, []string{"user one", "message Mine", "turn_end"})
}
