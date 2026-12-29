package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/codex/codextest"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/host"
	"github.com/nednella/orchestrator/internal/thread"
	"github.com/nednella/orchestrator/internal/usage"
)

type run struct {
	t                         *testing.T
	socket, log, record, gate string
	echo                      *syncBuffer
	events                    chan chat.Event
	done                      chan error
	// sleep ends the run as the app does.
	sleep context.CancelFunc
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// start runs the host on a fake codex that follows steps.
func start(t *testing.T, launch agent.Launch, steps []string, tune ...func(*host.Config)) *run {
	t.Helper()
	dir := t.TempDir()
	// A socket's path has at most 104 bytes on macOS, which t.TempDir can take up.
	short, err := os.MkdirTemp("/tmp", "codex")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(short) })
	r := &run{
		t: t, socket: filepath.Join(short, "h.sock"), log: filepath.Join(dir, "chat.jsonl"), record: filepath.Join(dir, "record.jsonl"), gate: filepath.Join(dir, "gate"),
		echo: &syncBuffer{}, events: make(chan chat.Event, 4096), done: make(chan error, 1),
	}
	play := filepath.Join(dir, "script.jsonl")
	for file, text := range map[string]string{play: strings.Join(steps, "\n"), r.record: ""} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c := host.Config{
		Log: r.log, Socket: r.socket, Dir: dir, Agent: Provider{}, Launch: launch, Echo: r.echo,
		Argv: []string{os.Args[0], "-test.run=^TestHelperFakeCodex$"},
		Env:  append(os.Environ(), "FAKE_CODEX_SCRIPT="+play, "FAKE_CODEX_RECORD="+r.record, "FAKE_CODEX_GATE="+r.gate),
	}
	for _, f := range tune {
		f(&c)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.sleep = cancel
	go func() {
		r.done <- host.Run(ctx, c)
		close(r.done)
	}()
	ready, readyDone := context.WithTimeout(context.Background(), 10*time.Second)
	defer readyDone()
	if err := host.Ready(ready, r.socket); err != nil {
		t.Fatal(err)
	}
	subscribed := make(chan struct{})
	go func() {
		defer close(subscribed)
		host.Subscribe(context.Background(), r.socket, 0, func(e chat.Event) { r.events <- e })
	}()
	// Live text is in no log, so only a stream that has begun carries it.
	if e := <-r.events; e.Kind != chat.KindStart {
		t.Errorf("the log starts with %+v", e)
	}
	t.Cleanup(func() {
		cancel()
		<-r.done
		<-subscribed
		if why, err := os.ReadFile(codextest.Failed(r.record)); err == nil {
			t.Errorf("%s", why)
		}
		if t.Failed() {
			t.Logf("the pane:\n%s", r.echo)
		}
	})
	return r
}

func env(vars ...string) func(*host.Config) {
	return func(c *host.Config) { c.Env = append(c.Env, vars...) }
}

func with(p agent.Connector) func(*host.Config) { return func(c *host.Config) { c.Agent = p } }

// until reads the chat's events up to the first that matches and returns them, each as a line. It leaves out what the
// start of a run, live text and the tokens say.
func (r *run) until(match func(chat.Event) bool) (lines []string, last chat.Event) {
	r.t.Helper()
	for {
		select {
		case e := <-r.events:
			if l := lineOf(e); l != "" {
				lines = append(lines, l)
			}
			if match(e) {
				return lines, e
			}
		case <-time.After(20 * time.Second):
			r.t.Fatalf("the event did not come in 20 s, after:\n%s", strings.Join(lines, "\n"))
		}
	}
}

func (r *run) untilKind(kind chat.Kind) ([]string, chat.Event) {
	r.t.Helper()
	return r.until(func(e chat.Event) bool { return e.Kind == kind })
}

// untilLine reads up to the event that lineOf gives as line.
func (r *run) untilLine(line string) []string {
	r.t.Helper()
	lines, _ := r.until(func(e chat.Event) bool { return lineOf(e) == line })
	return lines
}

func lineOf(e chat.Event) string {
	words := []string{string(e.Kind)}
	switch e.Kind {
	case chat.KindStart, chat.KindInit, chat.KindMode, chat.KindDelta, chat.KindThinking, chat.KindUsage:
		return ""
	case chat.KindToolUse:
		words = append(words, e.Tool, string(e.Input))
	case chat.KindTaskStart:
		words = append(words, e.Tool, e.Text)
	case chat.KindApproval:
	default:
		if e.Text != "" {
			words = append(words, e.Text)
		}
	}
	if e.Error {
		words = append(words, "failed")
	}
	if e.Stop != "" {
		words = append(words, e.Stop)
	}
	if e.Agent != "" {
		words[0] = e.Agent + "> " + words[0]
	}
	return strings.Join(words, " ")
}

func (r *run) send(text string) string {
	r.t.Helper()
	id, err := host.SendMessage(r.ctx(), r.socket, host.Message{Text: text})
	if err != nil {
		r.t.Fatal(err)
	}
	return id
}

// open lets the fake codex go on that waits at its gate.
func (r *run) open() {
	r.t.Helper()
	if err := os.WriteFile(r.gate, nil, 0o600); err != nil {
		r.t.Fatal(err)
	}
}

// untilWrote waits for the nth line of the method that the connection writes to codex.
func (r *run) untilWrote(method string, nth int) string {
	r.t.Helper()
	for ctx := r.ctx(); ctx.Err() == nil; time.Sleep(time.Millisecond) {
		if lines := r.wrote(method); len(lines) >= nth {
			return lines[nth-1]
		}
	}
	r.t.Fatalf("the connection did not write %q %d times", method, nth)
	return ""
}

// untilLogged waits for the text of a logs step in the pane.
func (r *run) untilLogged(text string) {
	r.t.Helper()
	for ctx := r.ctx(); ctx.Err() == nil; time.Sleep(time.Millisecond) {
		if strings.Contains(r.echo.String(), "codex: "+text+"\n") {
			return
		}
	}
	r.t.Fatalf("the pane does not show %q", text)
}

func (r *run) interrupt() {
	r.t.Helper()
	if err := host.Interrupt(r.ctx(), r.socket); err != nil {
		r.t.Fatal(err)
	}
}

func (r *run) ctx() context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	r.t.Cleanup(cancel)
	return ctx
}

// wrote is every line the client wrote for the methods, in their order.
func (r *run) wrote(methods ...string) []string {
	r.t.Helper()
	data, err := os.ReadFile(r.record)
	if err != nil {
		r.t.Fatal(err)
	}
	var lines []string
	for line := range strings.Lines(string(data)) {
		var m codextest.Msg
		// The fake may be writing the last line.
		if json.Unmarshal([]byte(line), &m) == nil && slices.Contains(methods, m.Method()) {
			lines = append(lines, strings.TrimSpace(line))
		}
	}
	return lines
}

// messages is the text of every message the client gave codex, after how it did.
func (r *run) messages() []string {
	r.t.Helper()
	var texts []string
	for _, line := range r.wrote("turn/start", "turn/steer") {
		var m struct {
			Method string
			Params struct{ Input []userInput }
		}
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			r.t.Fatal(err)
		}
		text := strings.TrimPrefix(m.Method, "turn/")
		for _, in := range m.Params.Input {
			text += " " + in.URL + in.Text
		}
		texts = append(texts, text)
	}
	return texts
}

// idle reports whether the host has nothing left to do.
func (r *run) idle() bool {
	r.t.Helper()
	idle, err := host.Hold(r.ctx(), r.socket)
	if err != nil {
		r.t.Fatal(err)
	}
	if err := host.Release(r.ctx(), r.socket); err != nil {
		r.t.Fatal(err)
	}
	return idle
}

func (r *run) endsIdle() {
	r.t.Helper()
	if !r.idle() {
		r.t.Error("the host is still busy")
	}
}

func same(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n%s\nwant:\n%s", what, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// paramsOf are the parameters of a line the client wrote.
func paramsOf(t *testing.T, line string) map[string]any {
	t.Helper()
	var m struct{ Params map[string]any }
	if err := json.Unmarshal([]byte(line), &m); err != nil {
		t.Fatal(err)
	}
	return m.Params
}

func TestAThreadStartsWithItsLaunch(t *testing.T) {
	t.Parallel()
	for _, access := range []thread.Access{thread.Read, thread.Supervised, thread.Full} {
		t.Run(string(access), func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{Model: "codex/gpt-6-luna", Effort: "low", Access: access, Prompt: "Be brief."}, replied(1, "OK"))
			_, init := r.untilKind(chat.KindInit)
			if init.Model != "codex/gpt-6-luna" || init.Effort != "low" || init.Cwd == "" {
				t.Errorf("init = %+v", init)
			}
			if _, mode := r.untilKind(chat.KindMode); mode.Text != chat.ModeOf(access) {
				t.Errorf("mode = %q", mode.Text)
			}
			r.send("hi")
			r.untilKind(chat.KindTurnEnd)
			r.endsIdle()

			client := paramsOf(t, r.wrote("initialize")[0])["clientInfo"].(map[string]any)
			if client["name"] != "orchestrator" {
				t.Errorf("the client says it is %v", client)
			}
			opened := paramsOf(t, r.wrote("thread/start")[0])
			for key, want := range map[string]any{
				"model": "gpt-6-luna", "sandbox": "read-only", "approvalPolicy": "on-request", "approvalsReviewer": "user",
			} {
				if opened[key] != want {
					t.Errorf("thread/start has %s %v, want %v", key, opened[key], want)
				}
			}
			for key, want := range map[string]any{"allow_login_shell": false, "features.shell_snapshot": false, "features.goals": false, "model_reasoning_effort": "low"} {
				if got := opened["config"].(map[string]any)[key]; got != want {
					t.Errorf("the config has %s %v, want %v", key, got, want)
				}
			}
			if turn := paramsOf(t, r.wrote("turn/start")[0]); turn["effort"] != "low" {
				t.Errorf("turn/start = %v", turn)
			}
		})
	}
}

// Codex writes a thread to disk at its first message, and a later run can resume no other.
func TestTheConversationIsNamedOnceCodexKeepsIt(t *testing.T) {
	t.Parallel()
	refused := script(asks(1, "turn/start", `{}`), refuses(1, "input is too large"))
	for name, tt := range map[string]struct {
		resume string
		steps  []string
		turns  int
		want   []string
	}{
		"a refused message":  {"", refused, 1, []string{""}},
		"the first messages": {"", script(replied(1, "One"), replied(2, "Two")), 2, []string{"", codextest.Thread}},
		"a resumed thread":   {"kept", refused, 1, []string{"kept"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{Resume: tt.resume}, tt.steps)
			for range tt.turns {
				r.send("hi")
				r.untilKind(chat.KindTurnEnd)
			}
			inits, err := chat.ReadLog(r.log, 0, chat.KindInit)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, e := range inits {
				got = append(got, e.ID)
			}
			same(t, "the conversation", got, tt.want)
		})
	}
}

func TestATurnAlwaysNamesItsEffort(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, script(replied(1, "OK"), replied(2, "OK")))
	if _, init := r.untilKind(chat.KindInit); init.Effort != "medium" {
		t.Errorf("init = %+v", init)
	}
	r.send("hi")
	r.untilKind(chat.KindTurnEnd)
	if err := host.ApplyFlags(r.ctx(), r.socket, Provider{}.EffortSettings("high")); err != nil {
		t.Fatal(err)
	}
	r.send("again")
	r.untilKind(chat.KindTurnEnd)
	for i, want := range []string{"medium", "high"} {
		if got := paramsOf(t, r.wrote("turn/start")[i])["effort"]; got != want {
			t.Errorf("turn %d runs at %v, want %s", i+1, got, want)
		}
	}
}

// The first numbers after a resume are those of the run before, and what codex cached is part of what went in.
func TestAResumedThreadCountsOnlyItsOwnTokens(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Resume: codextest.Thread, Prompt: "Be brief."}, recorded(t, "resume"))
	r.send("one")
	var counted []usage.Tokens
	count := func(e chat.Event) bool {
		if e.Kind == chat.KindUsage {
			var tokens usage.Tokens
			if err := json.Unmarshal(e.Input, &tokens); err != nil || e.Model != "codex/gpt-6-luna" {
				t.Errorf("usage = %+v: %v", e, err)
			}
			counted = append(counted, tokens)
		}
		return e.Kind == chat.KindTurnEnd
	}
	r.until(count)
	r.send("two")
	r.until(count)
	want := []usage.Tokens{resumedTokens(11905, 11516, 5), resumedTokens(11936, 11902, 6)}
	if !slices.Equal(counted, want) {
		t.Errorf("counted %+v, want %+v", counted, want)
	}
	if got := r.wrote("thread/start"); got != nil {
		t.Errorf("a new thread: %s", got)
	}
	resumed := paramsOf(t, r.wrote("thread/resume")[0])
	if resumed["threadId"] != codextest.Thread || resumed["excludeTurns"] != true || resumed["sandbox"] != "read-only" {
		t.Errorf("thread/resume = %v", resumed)
	}
}

func resumedTokens(input, cached, output int64) usage.Tokens {
	return usage.Tokens{Input: input - cached, CacheRead: cached, Output: output, Unpriced: input + output}
}

func TestTheSameTotalIsCountedOnce(t *testing.T) {
	t.Parallel()
	used := func(total int) string {
		return tells("thread/tokenUsage/updated", object(map[string]any{"turnId": "turn-1", "tokenUsage": map[string]any{
			"total": map[string]int{"inputTokens": total, "outputTokens": 9},
			"last":  map[string]int{"inputTokens": 100, "cachedInputTokens": 60, "cacheWriteInputTokens": 30, "outputTokens": 9, "reasoningOutputTokens": 4},
		}}))
	}
	r := start(t, agent.Launch{}, script(begins(1), used(100), used(100), used(200), ends(1, "completed")))
	r.send("hi")
	var counted []string
	r.until(func(e chat.Event) bool {
		if e.Kind == chat.KindUsage {
			counted = append(counted, string(e.Input))
		}
		return e.Kind == chat.KindTurnEnd
	})
	call := `{"input":10,"output":9,"cacheRead":60,"cacheWrite":30,"thinking":4,"unpriced":109}`
	same(t, "usage", counted, []string{call, call})
}

func TestAFailedStartEndsTheRunWithItsReason(t *testing.T) {
	t.Parallel()
	quick := Provider{handshake: time.Second}
	for _, tt := range []struct {
		name, env, resume, want string
		p                       Provider
	}{
		{"an old codex", "FAKE_CODEX_VERSION=0.179.2", "", "Codex 0.179.2 is too old for orchestrator: run `codex update` in a terminal", Provider{}},
		{"signed out", `FAKE_CODEX_ACCOUNT={"account":null,"requiresOpenaiAuth":true}`, "", errSignedOut.Error(), Provider{}},
		{"an API key", `FAKE_CODEX_ACCOUNT={"account":{"type":"apiKey"},"requiresOpenaiAuth":true}`, "", errAPIKey.Error(), Provider{}},
		{"a thread that is gone", `FAKE_CODEX_REFUSES=thread/resume {"code":-32600,"message":"no rollout found for thread id x"}`, "x", errGone.Error(), Provider{}},
		{"a thread in use", `FAKE_CODEX_REFUSES=thread/resume {"code":-32600,"message":"thread x already has an active writer"}`, "x", errInUse.Error(), Provider{}},
		{"another refusal", `FAKE_CODEX_REFUSES=thread/start {"code":-32600,"message":"bad config"}`, "", "Codex refused: bad config", Provider{}},
		{"no answer", "FAKE_CODEX_SILENT=1", "", "Codex did not start its session in time", quick},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			opened := []string{tt.env}
			if tt.p.handshake == 0 {
				opened = append(opened, "FAKE_CODEX_GATED=1")
			}
			r := start(t, agent.Launch{Resume: tt.resume}, nil, with(tt.p), env(opened...))
			r.send("hi")
			r.open()
			lines, _ := r.untilKind(chat.KindExit)
			same(t, "events", lines, []string{"user hi", "unsent hi failed", "exit " + tt.want + " failed"})
			if got := r.messages(); got != nil {
				t.Errorf("codex got %q", got)
			}
		})
	}
}

func TestACodexThatEndsAtItsStartSaysWhy(t *testing.T) {
	t.Parallel()
	const waits = `while [ ! -e "$FAKE_CODEX_GATE" ]; do sleep 0.01; done; `
	const greets = `read a; echo '{"id":1,"result":{"userAgent":"orchestrator/0.180.0"}}'; read b; read c; read d; `
	const before = "Codex ended before its session started"
	long := strings.Repeat("é", saidMost)
	for name, tt := range map[string]struct{ script, want string }{
		"nothing on stderr":     {"exit 1", before},
		"no failure":            {"exit 0", before},
		"its first line":        {"echo 'unexpected argument' >&2; echo 'For more, try --help' >&2; exit 2", before + ": unexpected argument"},
		"its error":             {"echo 'WARNING: no aliases' >&2; echo 'Error: no home' >&2; echo 'Caused by: x' >&2; exit 1", before + ": no home"},
		"a long line":           {"echo 'Error: " + long + "é' >&2; exit 1", before + ": " + long + "…"},
		"the token":             {"echo 'Error: token " + secret + " is bad' >&2; exit 1", before + ": token … is bad"},
		"once it was greeted":   {greets + "echo 'Error: no disk' >&2; exit 1", before + ": no disk"},
		"with its thread open":  {greets + `echo '{"id":3,"result":{"thread":{"id":"t"},"model":"m"}}'; echo 'Error: no disk' >&2; exit 1`, before + ": no disk"},
		"with its account read": {greets + `echo '{"id":2,"result":{}}'; echo 'Error: no disk' >&2; exit 1`, before + ": no disk"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			launch, _ := withServer(t, agent.Launch{Effort: "low"})
			r := start(t, launch, nil, func(c *host.Config) { c.Argv = []string{"/bin/sh", "-c", waits + tt.script} })
			r.send("hi")
			r.open()
			lines, _ := r.untilKind(chat.KindExit)
			same(t, "events", lines, []string{"user hi", "unsent hi failed", "exit " + tt.want + " failed"})
			r.hides()
		})
	}
}

func TestAMissingCodexIsNamed(t *testing.T) {
	t.Parallel()
	_, err := Provider{}.Connect(t.Context(), agent.Start{Dir: t.TempDir(), Argv: []string{"codex-that-is-not-there"}, Echo: &syncBuffer{}}, nil)
	if err != errNotInstalled {
		t.Errorf("err = %v", err)
	}
}
