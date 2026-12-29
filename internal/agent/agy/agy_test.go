package agy

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/agy/agytest"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/host"
	"github.com/nednella/orchestrator/internal/prompts"
	"github.com/nednella/orchestrator/internal/thread"
)

// fast are the waits of a connection in the tests that do not measure them: long enough that none ends a turn agy ends.
var fast = Provider{handshake: 20 * time.Second, quiet: 100 * time.Millisecond, silence: 20 * time.Second, promptSilence: 20 * time.Second, cancelGrace: 20 * time.Second, accessLimit: 9 * time.Second}

type run struct {
	t                         *testing.T
	socket, log, record, gate string
	echo                      *syncBuffer
	events                    chan chat.Event
	stop                      context.CancelFunc
	done                      chan error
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

// start runs the host on a fake agy that follows steps.
func start(t *testing.T, launch agent.Launch, steps []string, tune ...func(*host.Config)) *run {
	t.Helper()
	dir := t.TempDir()
	// A socket's path has at most 104 bytes on macOS, which t.TempDir can take up.
	short, err := os.MkdirTemp("/tmp", "agy")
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
		Log: r.log, Socket: r.socket, Dir: dir, Agent: fast, Launch: launch, Echo: r.echo,
		Argv: []string{os.Args[0], "-test.run=^TestHelperFakeAgy$"},
		Env:  append(os.Environ(), "FAKE_AGY_SCRIPT="+play, "FAKE_AGY_RECORD="+r.record, "FAKE_AGY_GATE="+r.gate, "HOME=/home/me"),
	}
	for _, f := range tune {
		f(&c)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.stop = cancel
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
		if t.Failed() {
			t.Logf("the pane:\n%s", r.echo)
		}
	})
	return r
}

func env(vars ...string) func(*host.Config) {
	return func(c *host.Config) { c.Env = append(c.Env, vars...) }
}

func waits(p Provider) func(*host.Config) { return func(c *host.Config) { c.Agent = p } }

// until reads the chat's events up to the first that matches and returns them, each as a line. It leaves out what the
// start of a run, live text and the messages' own events say.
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
		case <-time.After(10 * time.Second):
			r.t.Fatalf("the event did not come in 10 s, after:\n%s", strings.Join(lines, "\n"))
		}
	}
}

func (r *run) untilKind(kind chat.Kind) ([]string, chat.Event) {
	r.t.Helper()
	return r.until(func(e chat.Event) bool { return e.Kind == kind })
}

func lineOf(e chat.Event) string {
	words := []string{string(e.Kind)}
	switch e.Kind {
	case chat.KindStart, chat.KindInit, chat.KindMode, chat.KindDelta, chat.KindThinking, chat.KindCommands, chat.KindUsage:
		return ""
	case chat.KindToolUse, chat.KindApproval, chat.KindTaskStart:
		words = append(words, e.Tool)
	case chat.KindToolResult:
	default:
		if e.Text != "" {
			words = append(words, e.Text)
		}
	}
	if e.Agent != "" {
		words = append(words, "of "+e.Agent)
	}
	if e.Error {
		words = append(words, "failed")
	}
	if e.Stop != "" {
		words = append(words, e.Stop)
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

// open lets the fake agy go on that waits at its gate.
func (r *run) open() {
	r.t.Helper()
	if err := os.WriteFile(r.gate, nil, 0o600); err != nil {
		r.t.Fatal(err)
	}
}

// untilWrote waits for the nth line of the method, "" for an answer, that the connection writes to agy.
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

func (r *run) interrupt() {
	r.t.Helper()
	if err := host.Interrupt(r.ctx(), r.socket); err != nil {
		r.t.Fatal(err)
	}
}

// setMode asks for the mode and returns once the connection has written the request, which is its nth of the run. The
// answer comes later.
func (r *run) setMode(mode string, nth int) <-chan error {
	r.t.Helper()
	got := make(chan error, 1)
	go func() { got <- host.SetMode(r.ctx(), r.socket, mode) }()
	r.untilWrote("session/set_mode", nth)
	return got
}

func (r *run) answer(id string, allow bool, reason string) {
	r.t.Helper()
	if err := host.Answer(r.ctx(), r.socket, id, allow, reason); err != nil {
		r.t.Fatal(err)
	}
}

func (r *run) ctx() context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	r.t.Cleanup(cancel)
	return ctx
}

// wrote is every line the client wrote for the method, "" for its replies.
func (r *run) wrote(method string) []string {
	r.t.Helper()
	data, err := os.ReadFile(r.record)
	if err != nil {
		r.t.Fatal(err)
	}
	var lines []string
	for line := range strings.Lines(string(data)) {
		var m agytest.Msg
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			r.t.Fatal(err)
		}
		if m.Method() != method {
			continue
		}
		lines = append(lines, strings.TrimSpace(line))
	}
	return lines
}

// prompts is the text of every prompt the client wrote.
func (r *run) prompts() []string {
	r.t.Helper()
	var texts []string
	for _, line := range r.wrote("session/prompt") {
		var m struct {
			Params struct{ Prompt []block }
		}
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			r.t.Fatal(err)
		}
		text := ""
		for _, b := range m.Params.Prompt {
			text += b.Type + ":" + b.Text
		}
		texts = append(texts, strings.TrimPrefix(text, "text:"))
	}
	return texts
}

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

func same(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n%s\nwant:\n%s", what, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func mcpConfig(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "mcp.json")
	config := `{"mcpServers":{"orchestrator":{"command":"/bin/orc","args":["mcp"],"env":{"ORCHESTRATOR_MCP_TOKEN":"secret","ORCHESTRATOR_CONTROL":"/c.sock"}}}}`
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTheTokenIsInNothingAgySays(t *testing.T) {
	t.Parallel()
	launch := agent.Launch{MCPConfig: mcpConfig(t)}
	server, err := agent.ReadMCPServer(launch.MCPConfig)
	if err != nil {
		t.Fatal(err)
	}
	config := "config: " + server.Token()
	if server.Token() == "" {
		t.Fatal("the thread has no token")
	}
	refused := fmt.Sprintf(`{"dir":"in","msg":{"id":4,"error":{"code":-32602,"message":%q}}}`, config)
	failed := updated(fmt.Sprintf(`{"sessionUpdate":"tool_call_update","toolCallId":"a","status":"failed","rawOutput":%q}`, config))
	half := len(config) - 5
	for name, tt := range map[string]struct {
		steps []string
		tune  func(*host.Config)
		want  string
	}{
		"on stderr": {replied(4, 1, "OK"), func(c *host.Config) {
			c.Argv = append([]string{"/bin/sh", "-c", `echo "` + config + `" >&2; exec "$0" "$@"`}, c.Argv...)
		}, "config: …\n"},
		"on stdout, as no JSON-RPC": {script(fmt.Sprintf(`{"dir":"raw","text":%q}`, config), replied(4, 1, "OK")), env(), "not JSON-RPC: config: …\n"},
		"in the error of a turn":    {script(prompted(4), refused), env(), "config: …"},
		"in why a turn ended":       {script(prompted(4), answered(4, config)), env(), "Antigravity ended the turn: config: …"},
		"in a failed call": {
			script(prompted(4), called(`{"toolCallId":"a","name":"run_command","rawInput":{"CommandLine":"x"}}`), failed, answered(4, "end_turn")), env(), "config: …",
		},
		"in a reply of two pieces": {script(prompted(4), said(1, config[:half]), said(1, config[half:]), replyEnded(), answered(4, "end_turn")), env(), "config: …"},
		"in why a start failed":    {script(`{"dir":"term"}`), env("FAKE_AGY_GATED=1", `FAKE_AGY_REFUSES=session/new {"code":-32602,"message":"`+config+`"}`), "config: …"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, launch, tt.steps, tt.tune)
			r.send("hi")
			r.open()
			r.until(func(e chat.Event) bool { return e.Kind == chat.KindTurnEnd || e.Kind == chat.KindExit })
			log, err := os.ReadFile(r.log)
			if err != nil {
				t.Fatal(err)
			}
			said := r.echo.String() + string(log)
			if strings.Contains(said, server.Token()) || !strings.Contains(said, tt.want) {
				t.Errorf("the pane and the chat log are\n%s\nwant %q in them and no token", said, tt.want)
			}
		})
	}
}

func TestASessionStartsWithItsLaunch(t *testing.T) {
	t.Parallel()
	launch := agent.Launch{Model: "agy/gemini-helium", Effort: "low", Access: thread.Supervised, Prompt: "Be brief.", MCPConfig: mcpConfig(t)}
	r := start(t, launch, replied(4, 1, "OK"))
	r.send("hi")
	_, first := r.untilKind(chat.KindInit)
	if first.ID != fakeSession || first.Model != "agy/gemini-helium" || first.Effort != "low" {
		t.Errorf("init = %+v", first)
	}
	if _, mode := r.untilKind(chat.KindMode); mode.Text != "default" {
		t.Errorf("mode = %q", mode.Text)
	}
	r.untilKind(chat.KindTurnEnd)

	var session struct {
		Params struct {
			Servers []mcpServer `json:"mcpServers"`
			Meta    struct {
				Antigravity antigravityMeta `json:"antigravity"`
			} `json:"_meta"`
		} `json:"params"`
	}
	if err := json.Unmarshal([]byte(r.wrote("session/new")[0]), &session); err != nil {
		t.Fatal(err)
	}
	meta := session.Params.Meta.Antigravity
	if meta.SystemPrompt == nil || meta.SystemPrompt.Append != "Be brief." {
		t.Errorf("system prompt = %+v", meta.SystemPrompt)
	}
	if len(session.Params.Servers) != 1 {
		t.Fatalf("servers = %+v", session.Params.Servers)
	}
	server := session.Params.Servers[0]
	if !strings.HasPrefix(server.Name, "orchestrator-") || len(server.Name) != len("orchestrator-12345678") || !slices.Equal(meta.EagerMCPServers, []string{server.Name}) {
		t.Errorf("server %q, eager %q", server.Name, meta.EagerMCPServers)
	}
	if want := []envVar{{"ORCHESTRATOR_CONTROL", "/c.sock"}, {"ORCHESTRATOR_MCP_TOKEN", "secret"}}; server.Command != "/bin/orc" || !slices.Equal(server.Args, []string{"mcp"}) || !slices.Equal(server.Env, want) {
		t.Errorf("server = %+v", server)
	}
	var options []string
	for _, line := range append(r.wrote("session/set_config_option"), r.wrote("session/set_mode")...) {
		var m struct {
			Params struct{ ConfigID, Value, ModeID string }
		}
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatal(err)
		}
		options = append(options, m.Params.ConfigID+" "+m.Params.Value+m.Params.ModeID)
	}
	same(t, "options", options, []string{"model gemini-helium", "thought_level low", " default"})
}

func TestAnInitNamesTheEffortAgyPicks(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Model: "agy/gemini-helium"}, nil)
	if _, init := r.untilKind(chat.KindInit); init.Model != "agy/gemini-helium" || init.Effort != "high" {
		t.Errorf("init = %+v, want agy's own level", init)
	}
	s := session{effort: "high"}
	s.readOptions(result(`{"configOptions":[{"id":"model","currentValue":"gemini-pro-orchestrator"},{"id":"mode","currentValue":"default"}]}`))
	if s.model != "gemini-pro-orchestrator" || s.effort != "" {
		t.Errorf("a model with no levels: %q at %q", s.model, s.effort)
	}
}

func TestAResumeKeepsTheSystemPromptItHas(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Resume: fakeSession, Prompt: "Be brief.", Access: thread.Read}, nil)
	if _, mode := r.untilKind(chat.KindMode); mode.Text != "plan" {
		t.Errorf("mode = %q", mode.Text)
	}
	if got := r.wrote("session/new"); got != nil {
		t.Errorf("a new session: %s", got)
	}
	if got := r.wrote("session/resume"); len(got) != 1 || !strings.Contains(got[0], fakeSession) || strings.Contains(got[0], "Be brief.") {
		t.Errorf("resume = %s", got)
	}
}

func TestAConversationThatIsGoneIsNamed(t *testing.T) {
	t.Parallel()
	refuses := `FAKE_AGY_REFUSES=session/resume {"code":-32603,"message":"Failed to read session ` + fakeSession + `; retry, or load it with session/load"}`
	r := start(t, agent.Launch{Resume: fakeSession}, nil, env("FAKE_AGY_DELAY=300ms", refuses))
	if _, exit := r.untilKind(chat.KindExit); exit.Text != "Antigravity no longer has this thread's conversation: start a new thread" {
		t.Errorf("exit = %+v", exit)
	}
}

func TestAFailedStartEndsTheRunWithItsReason(t *testing.T) {
	t.Parallel()
	quick := fast
	quick.handshake = 2 * time.Second
	const gated = "FAKE_AGY_GATED=1"
	for _, tt := range []struct {
		name, env, want string
		p               Provider
	}{
		{"an old agy", "FAKE_AGY_VERSION=1.5.25", "Antigravity 1.5.25 is too old for orchestrator: run `agy update` in a terminal", fast},
		{"signed out", `FAKE_AGY_REFUSES=session/new {"code":-32000,"message":"Authentication required"}`, "Antigravity is not signed in: run `agy login` in a terminal", fast},
		{"an unknown model", `FAKE_AGY_REFUSES=session/set_config_option {"code":-32602,"message":"Unknown model ID: x"}`, "Unknown model ID: x", fast},
		{"no answer", "FAKE_AGY_SILENT=1", "Antigravity did not start its session in time", quick},
		{"an answer after the limit", "FAKE_AGY_LATE=1", "Antigravity did not start its session in time", quick},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			opened := []string{tt.env}
			if tt.p.handshake == fast.handshake {
				opened = append(opened, gated)
			}
			r := start(t, agent.Launch{Model: "agy/x"}, script(`{"dir":"term"}`, paused(300)), waits(tt.p), env(opened...))
			r.send("hi")
			r.open()
			lines, exit := r.untilKind(chat.KindExit)
			if exit.Text != tt.want || !exit.Error {
				t.Errorf("exit = %+v, want %q", exit, tt.want)
			}
			same(t, "events", lines, []string{"user hi", "unsent hi failed", "exit " + tt.want + " failed"})
			if got := r.prompts(); got != nil {
				t.Errorf("agy got %q", got)
			}
		})
	}
}

func TestACommandAsksAndRuns(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, recorded(t, "command"))
	r.send("go")
	before, ask := r.untilKind(chat.KindApproval)
	same(t, "before the answer", before, []string{"user go", "tool_use Bash", "approval Bash"})
	if want := `{"command":"touch made.txt","description":"Create made.txt file"}`; string(ask.Input) != want || ask.Parent != "call_1" {
		t.Errorf("approval = %+v", ask)
	}
	r.answer(ask.ID, true, "")
	after, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "after it", after, []string{"answer allow", "tool_result", "message done", "turn_end"})
}

func TestASteerJoinsTheTurn(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, recorded(t, "steer"))
	r.send("go")
	_, ask := r.untilKind(chat.KindApproval)
	r.answer(ask.ID, true, "")
	r.untilKind(chat.KindAnswer)
	steer := r.send("also")
	var all []string
	for range 2 {
		lines, ask := r.untilKind(chat.KindApproval)
		all = append(all, lines...)
		r.answer(ask.ID, true, "")
	}
	lines, _ := r.untilKind(chat.KindTurnEnd)
	all = append(all, lines...)
	same(t, "events", all, []string{
		"queued also", "user also", "tool_result", "tool_use Bash", "approval Bash", "answer allow", "tool_result",
		"tool_use Bash", "approval Bash", "answer allow", "tool_result",
		"message Ran `sleep 4`, printed `one`, and printed `two` — all exited with code 0 (PINEAPPLE).", "turn_end",
	})
	if steer == "" || !r.idle() {
		t.Error("the host is busy after the turn")
	}
}

func TestMessagesThatWaitTogetherJoinInOrder(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(prompted(4), gate, said(1, "Working"), joined(4, 3), gate, said(2, "All"), replyEnded(), answered(4, "end_turn")))
	for _, text := range []string{"go", "two", "three", "four"} {
		r.send(text)
	}
	r.open()
	joining, _ := r.until(func(e chat.Event) bool {
		return e.Kind == chat.KindTurnEnd || e.Kind == chat.KindUser && e.Text == "four"
	})
	same(t, "events", joining, []string{"user go", "queued two", "queued three", "queued four", "message Working", "user two", "user three", "user four"})
	if r.idle() {
		t.Error("the host is idle while agy works")
	}
	r.open()
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the end", lines, []string{"message All", "turn_end"})
	same(t, "prompts", r.prompts(), []string{"go", "two", "three", "four"})
	if !r.idle() {
		t.Error("the host is busy after the turn")
	}
}

func TestAnAnswerOutOfOrderDoesNotEndTheTurn(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(prompted(4), gate, said(1, "Working"), prompted(5), answered(4, "end_turn"),
		prompted(6), answered(6, "end_turn"), said(2, "Both"), replyEnded(), answered(5, "end_turn")))
	for _, text := range []string{"go", "two", "three"} {
		r.send(text)
	}
	r.open()
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events", lines, []string{"user go", "queued two", "queued three", "message Working", "user two", "user three", "message Both", "turn_end"})
	if !r.idle() {
		t.Error("the host is busy after the turn")
	}
}

func TestADenialsReasonContinuesTheTurn(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(recorded(t, "deny"), replied(5, 5, "Using ok.txt")))
	r.send("go")
	r.untilKind(chat.KindApproval)
	r.send("use ok.txt")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events", lines, []string{"answer deny", "user use ok.txt", "tool_result failed", "message Using ok.txt", "turn_end"})
	same(t, "prompts", r.prompts(), []string{"go", prompts.Denied("use ok.txt", nil)})
	if !r.idle() {
		t.Error("the host is busy after the turn")
	}
}

func TestOneReasonForSeveralDenialsIsToldOnce(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(recorded(t, "deny-two"), replied(5, 5, "Neither")))
	r.send("go")
	r.untilKind(chat.KindApproval)
	r.untilKind(chat.KindApproval)
	r.send("neither")
	r.untilKind(chat.KindTurnEnd)
	same(t, "prompts", r.prompts(), []string{"go", prompts.Denied("neither", nil)})
}

func TestADenialWithNoReasonEndsTheTurn(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(recorded(t, "deny-two"), replied(5, 5, "Hello")))
	r.send("go")
	_, first := r.untilKind(chat.KindApproval)
	r.untilKind(chat.KindApproval)
	r.answer(first.ID, false, "")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events", lines, []string{"answer deny", "cancel", "tool_result failed", "tool_result failed", "turn_end"})
	r.send("hi")
	r.untilKind(chat.KindTurnEnd)
	same(t, "prompts", r.prompts(), []string{"go", "hi"})
}

func TestAMessageWaitsBehindTheReasonOfADenial(t *testing.T) {
	t.Parallel()
	recording := recorded(t, "deny")
	denial := slices.IndexFunc(recording, func(s string) bool { return strings.HasPrefix(s, `{"dir":"out","msg":{"id":"1"`) }) + 1
	r := start(t, agent.Launch{Access: thread.Supervised}, script(recording[:denial], gate, recording[denial:],
		prompted(5), said(5, "Using"), prompted(6), answered(5, "end_turn"), said(6, " both"), replyEnded(), answered(6, "end_turn")))
	r.send("go")
	_, ask := r.untilKind(chat.KindApproval)
	r.answer(ask.ID, false, "use ok.txt")
	r.send("and more")
	r.open()
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events", lines, []string{"answer deny", "queued and more", "tool_result failed", "message Using", "user and more", "message  both", "turn_end"})
	same(t, "prompts", r.prompts(), []string{"go", "use ok.txt", "and more"})
}

func TestAPromptAgyRefusesOverAnAnswerIsSentAgain(t *testing.T) {
	t.Parallel()
	refused := `{"dir":"in","msg":{"id":5,"error":{"code":-32603,"message":"Can't add this prompt to session x: the running prompt is waiting for a permission or question answer; answer it or send session/cancel, then send this prompt again"}}}`
	r := start(t, agent.Launch{Access: thread.Supervised}, script(prompted(4), said(1, "Working"), prompted(5), refused, prompted(6), answered(4, "end_turn"), said(2, "Both"), answered(6, "end_turn")))
	r.send("go")
	r.untilKind(chat.KindDelta)
	r.send("also")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events", lines, []string{"queued also", "message Working", "user also", "message Both", "turn_end"})
}

func TestAMessageAgyRefusesIsUnsent(t *testing.T) {
	t.Parallel()
	refused := `{"dir":"in","msg":{"id":5,"error":{"code":-32602,"message":"Prompt is too long"}}}`
	r := start(t, agent.Launch{Access: thread.Supervised}, script(prompted(4), said(1, "Working"), prompted(5), refused, answered(4, "end_turn")))
	r.send("go")
	r.untilKind(chat.KindDelta)
	r.send("also")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events", lines, []string{"queued also", "unsent also", "message Working", "turn_end"})
	if !strings.Contains(r.echo.String(), "agy refused a message: Prompt is too long") {
		t.Errorf("the pane does not say why:\n%s", r.echo)
	}
}

func TestAMessageBehindARefusedOneIsSent(t *testing.T) {
	t.Parallel()
	refused := `{"dir":"in","msg":{"id":5,"error":{"code":-32602,"message":"Prompt is too long"}}}`
	r := start(t, agent.Launch{Access: thread.Supervised}, script(prompted(4), gate, said(1, "Working"), prompted(5), refused, prompted(6), answered(4, "end_turn"), said(2, "Fine"), answered(6, "end_turn")))
	for _, text := range []string{"go", "long", "short"} {
		r.send(text)
	}
	r.open()
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events", lines, []string{"user go", "queued long", "queued short", "unsent long", "message Working", "user short", "message Fine", "turn_end"})
	if !r.idle() {
		t.Error("the host is busy after the turn")
	}
}

func TestAStopKeepsTheMessagesThatWait(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(prompted(4), gate, cancelled(), answered(4, "cancelled"),
		prompted(5), said(2, "Next"), joined(5, 2), said(3, "All"), answered(5, "end_turn")))
	for _, text := range []string{"go", "two", "three", "four"} {
		r.send(text)
	}
	r.untilWrote("session/prompt", 1)
	r.open()
	r.interrupt()
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the stopped turn", lines, []string{"user go", "queued two", "queued three", "queued four", "interrupt", "turn_end failed"})
	lines, _ = r.untilKind(chat.KindTurnEnd)
	same(t, "the next turn", lines, []string{"user two", "message Next", "user three", "user four", "message All", "turn_end"})
	same(t, "prompts", r.prompts(), []string{"go", "two", "three", "four"})
	if !r.idle() {
		t.Error("the host is busy after the turn")
	}
}

func TestAStopThatOvertakesAMessageRunsItNext(t *testing.T) {
	t.Parallel()
	next := func(id int) []string {
		return []string{said(2, "Two"), joined(id, 1), said(3, "Three"), answered(id, "end_turn")}
	}
	again := []string{"go", "two", "two", "three"}
	asked := []string{"go", "two", prompts.StoppedOver(), "three"}
	for name, tt := range map[string]struct {
		steps   []string
		prompts []string
	}{
		"run at once":              {script(answered(4, "cancelled"), next(5)), []string{"go", "two", "three"}},
		"cancelled":                {script(said(1, " "), answered(4, "cancelled"), answered(5, "cancelled"), prompted(6), next(6)), asked},
		"cancelled once it joined": {script(answered(4, "end_turn"), answered(5, "cancelled"), prompted(6), next(6)), asked},
		"cancelled first":          {script(answered(5, "cancelled"), answered(4, "cancelled"), prompted(6), next(6)), asked},
		"cancelled after more of the stopped reply": {script(answered(4, "end_turn"), said(1, " on"), said(1, " it"), answered(5, "cancelled"), prompted(6), next(6)), asked},
		"cancelled after the end of a stopped call": {script(answered(4, "end_turn"), ended("call_1", "failed"), answered(5, "cancelled"), prompted(6), next(6)), asked},
		"refused":                {script(stopping(5), answered(4, "cancelled"), prompted(6), next(6)), again},
		"refused after the turn": {script(answered(4, "cancelled"), stopping(5), prompted(6), next(6)), again},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{Access: thread.Supervised}, script(prompted(4), called(`{"toolCallId":"call_1"}`), said(1, "Working"), prompted(5), cancelled(), gate, tt.steps))
			r.send("go")
			r.untilKind(chat.KindDelta)
			id := r.send("two")
			r.untilWrote("session/prompt", 2)
			if err := host.SendNow(r.ctx(), r.socket, id); err != nil {
				t.Fatal(err)
			}
			r.untilKind(chat.KindMessage)
			r.send("three")
			r.open()
			lines, _ := r.untilKind(chat.KindTurnEnd)
			same(t, "the stopped turn", lines, []string{"queued three", "turn_end failed"})
			lines, _ = r.untilKind(chat.KindTurnEnd)
			lines = slices.DeleteFunc(lines, func(l string) bool { return strings.HasPrefix(l, "tool_result") || l == "message  on it" })
			same(t, "the next turn", lines, []string{"user two", "message Two", "user three", "message Three", "turn_end"})
			same(t, "prompts", r.prompts(), tt.prompts)
			if !r.idle() {
				t.Error("the host is busy after the turn")
			}
		})
	}
}

func TestAMessageCancelledAfterMoreOfTheStoppedReplyIsAnswered(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(prompted(4), said(1, "Working"), prompted(5), cancelled(),
		answered(4, "end_turn"), said(1, " on"), said(1, " it"), answered(5, "cancelled"), replied(6, 3, "Two")))
	r.send("go")
	r.untilKind(chat.KindDelta)
	r.send("two")
	r.untilWrote("session/prompt", 2)
	r.interrupt()
	r.untilKind(chat.KindTurnEnd)
	var uuids []string
	lines, _ := r.until(func(e chat.Event) bool {
		if e.Kind == chat.KindMessage {
			uuids = append(uuids, stepOf(e.UUID))
		}
		return e.Kind == chat.KindTurnEnd
	})
	same(t, "the next turn", lines, []string{"user two", "message  on it", "message Two", "turn_end"})
	same(t, "the steps to fork at", uuids, []string{"", "step-3"})
	same(t, "prompts", r.prompts(), []string{"go", "two", prompts.StoppedOver()})
	if !r.idle() {
		t.Error("the host is busy after the turn")
	}
}

func TestASecondStopEndsTheMessageThatTheFirstOvertook(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(prompted(4), said(1, "Working"), prompted(5), cancelled(), answered(4, "cancelled"),
		cancelled(), answered(5, "cancelled"), replied(6, 2, "Next")))
	r.send("go")
	r.untilKind(chat.KindDelta)
	r.send("two")
	r.untilWrote("session/prompt", 2)
	r.interrupt()
	r.until(func(e chat.Event) bool { return e.Kind == chat.KindUser && e.Text == "two" })
	r.interrupt()
	r.untilKind(chat.KindTurnEnd)
	r.send("next")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the next turn", lines, []string{"user next", "message Next", "turn_end"})
	same(t, "prompts", r.prompts(), []string{"go", "two", "next"})
}

func TestAMessageThatAStopOvertookIsThenAsAnyOther(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		later []string
		steps []string
		want  []string
	}{
		"answered out of order": {
			[]string{"three"},
			script(said(2, "Two"), prompted(6), answered(6, "end_turn"), said(3, "Three"), answered(5, "end_turn")),
			[]string{"queued three", "message Two", "user three", "message Three", "turn_end"},
		},
		"cancelled by agy after its reply": {
			nil,
			script(said(2, "Two"), replyEnded(), answered(5, "cancelled")),
			[]string{"message Two", "turn_end Antigravity cancelled the turn failed"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{Access: thread.Supervised}, script(prompted(4), said(1, "Working"), prompted(5), cancelled(), answered(4, "cancelled"), gate, tt.steps))
			r.send("go")
			r.untilKind(chat.KindDelta)
			r.send("two")
			r.untilWrote("session/prompt", 2)
			r.interrupt()
			r.until(func(e chat.Event) bool { return e.Kind == chat.KindUser && e.Text == "two" })
			for _, text := range tt.later {
				r.send(text)
			}
			r.open()
			lines, _ := r.untilKind(chat.KindTurnEnd)
			same(t, "events", lines, tt.want)
			if !r.idle() {
				t.Error("the host is busy after the turn")
			}
		})
	}
}

// lateStop holds the owner's last stop back from the connection until the chat shows the message two as taken in, as when
// agy's answer to a prompt comes just after the host logged the stop.
type lateStop struct {
	agent.Connector
	before int
	run    chan *run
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
	if c.stop.before == 0 {
		r := <-c.stop.run
		r.open()
		for ctx := r.ctx(); ctx.Err() == nil && !strings.Contains(r.echo.String(), "you: two"); {
			time.Sleep(time.Millisecond)
		}
	}
	c.stop.before--
	return c.Connection.Interrupt(queued)
}

func TestAMessageTakenInAfterTheOwnersStopRunsNext(t *testing.T) {
	t.Parallel()
	joining := script(prompted(4), said(1, "Working"), prompted(5))
	next := script(said(3, "Two"), joined(6, 1), said(5, "Three"), answered(6, "end_turn"))
	resumed := script(answered(5, "cancelled"), prompted(6), next)
	asked := []string{"go", "two", prompts.StoppedOver(), "three"}
	for name, tt := range map[string]struct {
		steps   []string
		joins   bool
		earlier int
		sendNow bool
		ended   string
		prompts []string
	}{
		"a stop":         {script(joining, gate, answered(4, "end_turn"), said(1, " on"), cancelled(), resumed), true, 0, false, "turn_end failed", asked},
		"a second stop":  {script(joining, cancelled(), gate, answered(4, "cancelled"), resumed), true, 1, false, "turn_end failed", asked},
		"after the turn": {script(prompted(4), gate, answered(4, "end_turn"), prompted(6), next), false, 0, false, "turn_end", []string{"go", "two", "three"}},
		"a Send now":     {script(joining, gate, answered(4, "end_turn"), cancelled(), resumed), true, 0, true, "turn_end failed", asked},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			late := &lateStop{Connector: fast, before: tt.earlier, run: make(chan *run, 1)}
			r := start(t, agent.Launch{Access: thread.Supervised}, tt.steps, func(c *host.Config) { c.Agent = late })
			late.run <- r
			r.send("go")
			r.untilWrote("session/prompt", 1)
			if tt.joins {
				r.untilKind(chat.KindDelta)
			}
			two := r.send("two")
			if tt.joins {
				r.untilWrote("session/prompt", 2)
			}
			r.send("three")
			for range tt.earlier {
				r.interrupt()
			}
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
			lines = slices.DeleteFunc(lines, func(l string) bool { return l == "message  on" })
			same(t, "the next turn", lines, []string{"user two", "message Two", "user three", "message Three", "turn_end"})
			same(t, "prompts", r.prompts(), tt.prompts)
			if !r.idle() {
				t.Error("the host is busy after the turn")
			}
		})
	}
}

func TestAStopEndsTheReasonOfADenialToo(t *testing.T) {
	t.Parallel()
	recording := recorded(t, "subagent")
	i := slices.IndexFunc(recording, func(s string) bool { return strings.HasPrefix(s, `{"dir":"out","msg":{"id":"1"`) })
	r := start(t, agent.Launch{Access: thread.Supervised}, script(recording[:i], chose(1, "deny"), prompted(5), cancelled(), answered(4, "cancelled"), answered(5, "cancelled"), replied(6, 2, "Next")))
	r.send("go")
	_, ask := r.untilKind(chat.KindApproval)
	r.answer(ask.ID, false, "not that")
	r.untilWrote("session/prompt", 2)
	r.interrupt()
	r.untilKind(chat.KindTurnEnd)
	r.send("next")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the next turn", lines, []string{"user next", "message Next", "turn_end"})
	same(t, "prompts", r.prompts()[1:], []string{"not that", "next"})
}

func TestAStopEndsAMessageThatWaitsToBeSentAgain(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		steps   []string
		stop    func(r *run)
		prompts []string
	}{
		"overtaken by the stop before": {
			script(prompted(4), said(1, "Working"), prompted(5), cancelled(), answered(4, "cancelled"), stopping(5), cancelled(), replied(6, 2, "Next")),
			func(r *run) {
				r.send("go")
				r.untilKind(chat.KindDelta)
				r.send("two")
				r.untilWrote("session/prompt", 2)
				r.interrupt()
				r.until(func(e chat.Event) bool { return e.Kind == chat.KindUser && e.Text == "two" })
			},
			[]string{"go", "two", "next"},
		},
		"sent after a stop that agy ignores": {
			script(prompted(4), cancelled(), prompted(5), stopping(5), said(1, "Late"), cancelled(), replied(6, 2, "Next")),
			func(r *run) {
				r.send("go")
				r.untilWrote("session/prompt", 1)
				r.interrupt()
				r.untilKind(chat.KindTurnEnd)
				r.send("two")
				r.untilKind(chat.KindDelta)
			},
			[]string{"go", "two", "next"},
		},
		"refused after the stop": {
			script(prompted(4), cancelled(), stopping(4), replied(5, 2, "Next")),
			func(r *run) {
				r.send("go")
				r.untilWrote("session/prompt", 1)
			},
			[]string{"go", "next"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			slow := fast
			slow.busyRetry, slow.cancelGrace = 2*time.Second, 500*time.Millisecond
			r := start(t, agent.Launch{Access: thread.Supervised}, tt.steps, waits(slow))
			tt.stop(r)
			r.interrupt()
			r.untilKind(chat.KindTurnEnd)
			if !r.idle() {
				t.Error("the host is busy after the stop")
			}
			r.send("next")
			lines, _ := r.untilKind(chat.KindTurnEnd)
			same(t, "the next turn", lines, []string{"user next", "message Next", "turn_end"})
			same(t, "prompts", r.prompts(), tt.prompts)
		})
	}
}

func TestAStopWithdrawsTheApproval(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, recorded(t, "cancel"))
	r.send("go")
	r.untilKind(chat.KindApproval)
	r.interrupt()
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events", lines, []string{"interrupt", "cancel", "tool_result failed", "turn_end failed"})
	r.send("again")
	lines, _ = r.untilKind(chat.KindTurnEnd)
	same(t, "the next turn", lines, []string{"user again", "message MANGO", "turn_end"})
}

func TestSendNowRunsTheHeldMessageNext(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(prompted(4), cancelled(), answered(4, "cancelled"), replied(5, 2, "Now")))
	r.untilKind(chat.KindMode)
	r.send("go")
	id := r.send("now")
	if err := host.SendNow(r.ctx(), r.socket, id); err != nil {
		t.Fatal(err)
	}
	r.untilKind(chat.KindTurnEnd)
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the next turn", lines, []string{"user now", "message Now", "turn_end"})
}

func TestAStopBeforeTheSessionTakesTheMessageBack(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, replied(4, 1, "Yes"), env("FAKE_AGY_GATED=1"))
	r.send("go")
	r.interrupt()
	r.untilKind(chat.KindTurnEnd)
	r.send("again")
	r.open()
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events", lines, []string{"user again", "message Yes", "turn_end"})
	same(t, "prompts", r.prompts(), []string{"again"})
}

func TestTwoStopsBeforeTheSessionTakeBothMessagesBack(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, nil, env("FAKE_AGY_GATED=1"))
	r.send("go")
	r.send("also")
	r.interrupt()
	r.untilKind(chat.KindTurnEnd)
	r.interrupt()
	lines, _ := r.untilKind(chat.KindUnsent)
	same(t, "events", lines, []string{"interrupt", "unsent also"})
	if !r.idle() {
		t.Error("the host is busy with no message left")
	}
}

func TestAnAgyThatIgnoresAStopDoesNotHoldTheHost(t *testing.T) {
	t.Parallel()
	quick := fast
	quick.cancelGrace = 100 * time.Millisecond
	r := start(t, agent.Launch{Access: thread.Supervised}, script(prompted(4), said(1, "Hm"), prompted(5)), waits(quick))
	r.send("go")
	r.untilKind(chat.KindDelta)
	r.send("also")
	r.interrupt()
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events", lines, []string{"queued also", "interrupt", "message Hm", "user also", "turn_end failed"})
	if !r.idle() {
		t.Error("the host is busy after the stop")
	}
}

func TestAnAskAfterAStopIsCancelled(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Full}, script(prompted(4), cancelled(), asked(1, editCall),
		`{"dir":"out","msg":{"id":"1","result":{"outcome":{"outcome":"cancelled"}}}}`, answered(4, "cancelled")))
	r.send("go")
	r.untilWrote("session/prompt", 1)
	r.interrupt()
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events", lines, []string{"user go", "interrupt", "tool_use Edit", "turn_end failed"})
}

func TestAPromptAgyLeavesOpenEnds(t *testing.T) {
	t.Parallel()
	quick := fast
	quick.promptSilence = 200 * time.Millisecond
	r := start(t, agent.Launch{Access: thread.Supervised}, script(prompted(4), said(1, "Hm"), cancelled()), waits(quick))
	r.send("go")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events", lines, []string{"user go", "message Hm", "turn_end Antigravity stopped answering failed"})
}

func TestASilentPromptWithARunningToolStaysOpen(t *testing.T) {
	t.Parallel()
	quick := fast
	quick.promptSilence = 100 * time.Millisecond
	r := start(t, agent.Launch{}, script(prompted(4), called(commandCall("sleep 9")), paused(500), ended("call_9", "completed"), answered(4, "end_turn")), waits(quick))
	r.send("go")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events", lines, []string{"user go", "tool_use Bash", "tool_result", "turn_end"})
}

func TestAFailedTurnSaysWhy(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(prompted(4), answered(4, "refusal")))
	r.send("go")
	if _, end := r.untilKind(chat.KindTurnEnd); !end.Error || !strings.Contains(end.Text, "agy usage") {
		t.Errorf("turn_end = %+v", end)
	}
}

const editCall = `{"toolCallId":"call_9","name":"edit_file","kind":"edit","rawInput":{"Path":"/home/me/work/a.txt","Target":"a","Replacement":"b"}}`

func commandCall(line string) string {
	return fmt.Sprintf(`{"toolCallId":"call_9","name":"run_command","kind":"execute","rawInput":{"CommandLine":%q}}`, line)
}

func TestReadRefusesAnEdit(t *testing.T) {
	t.Parallel()
	refusal := func(request, prompt int) []string {
		call := strings.Replace(editCall, "call_9", fmt.Sprintf("call_%d", request), 1)
		return script(prompted(prompt), asked(request, call), chose(request, "deny"), ended(fmt.Sprintf("call_%d", request), "failed"), answered(prompt, "end_turn"))
	}
	r := start(t, agent.Launch{Access: thread.Read}, script(refusal(1, 4), refusal(2, 5), refusal(3, 6), refusal(4, 7)))
	r.send("go")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	call := []string{"tool_use Edit", "tool_result failed"}
	same(t, "events", lines, slices.Concat([]string{"user go"}, call, call, call, call, []string{"turn_end"}))
	why := prompts.ReadRefused()
	same(t, "prompts", r.prompts(), []string{"go", why, why, why})
}

func TestReadAsksForACommandAndWritesItsPlan(t *testing.T) {
	t.Parallel()
	plan := `{"toolCallId":"call_8","name":"write_file","kind":"edit","rawInput":{"Path":"/home/me/.gemini/antigravity-cli/brain/` + fakeSession + `/notes.md","Content":"x"}}`
	r := start(t, agent.Launch{Access: thread.Read}, script(prompted(4), asked(1, plan), chose(1, "allow"), ended("call_8", "completed"),
		asked(2, `{"toolCallId":"call_9","name":"run_command","kind":"execute","rawInput":{"CommandLine":"ls"}}`)))
	r.send("go")
	lines, _ := r.untilKind(chat.KindApproval)
	same(t, "events", lines, []string{"user go", "tool_use Write", "tool_result", "tool_use Bash", "approval Bash"})
}

func TestFullAllowsEveryKnownAsk(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Full}, script(prompted(4), asked(1, editCall), chose(1, "allow"), ended("call_9", "completed"), answered(4, "end_turn")))
	if _, mode := r.untilKind(chat.KindMode); mode.Text != "bypassPermissions" {
		t.Errorf("mode = %q", mode.Text)
	}
	r.send("go")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events", lines, []string{"user go", "tool_use Edit", "tool_result", "turn_end"})
}

func TestAnUnknownAskGoesToTheOwner(t *testing.T) {
	t.Parallel()
	unknownKind := asked(1, `{"toolCallId":"call_9","name":"edit_file","kind":"teleport","rawInput":{}}`)
	noOption := asked(1, editCall)
	noOption[1] = strings.Replace(noOption[1], "allow_once", "allow_always", 1)
	for _, access := range []thread.Access{thread.Read, thread.Full} {
		for name, ask := range map[string][]string{"kind": unknownKind, "option": noOption} {
			t.Run(string(access)+" "+name, func(t *testing.T) {
				t.Parallel()
				r := start(t, agent.Launch{Access: access}, script(prompted(4), ask))
				r.send("go")
				r.untilKind(chat.KindApproval)
			})
		}
	}
}

func TestAnAccessChangeCountsAtOnce(t *testing.T) {
	t.Parallel()
	turn := func(prompt int, answer string) []string {
		call := strings.Replace(editCall, "call_9", fmt.Sprintf("call_%d", prompt), 1)
		return script(prompted(prompt), asked(prompt, call), chose(prompt, answer), ended(fmt.Sprintf("call_%d", prompt), "completed"), answered(prompt, "end_turn"))
	}
	r := start(t, agent.Launch{Access: thread.Read}, script(turn(4, "allow"), turn(5, "allow")))
	r.untilKind(chat.KindMode)
	if err := host.SetMode(r.ctx(), r.socket, "default"); err != nil {
		t.Fatal(err)
	}
	r.send("go")
	_, ask := r.untilKind(chat.KindApproval)
	r.answer(ask.ID, true, "")
	r.untilKind(chat.KindTurnEnd)
	if err := host.SetMode(r.ctx(), r.socket, "bypassPermissions"); err != nil {
		t.Fatal(err)
	}
	r.send("go on")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events in Full", lines, []string{"user go on", "tool_use Edit", "tool_result", "turn_end"})
	if got := r.wrote("session/set_mode"); len(got) != 3 || !strings.Contains(got[1], `"default"`) || !strings.Contains(got[2], `"default"`) {
		t.Errorf("modes = %s", got)
	}
}

func TestThreadCommandsRunUnasked(t *testing.T) {
	t.Parallel()
	command := commandCall("agent-browser open http://localhost:1")
	r := start(t, agent.Launch{Access: thread.Read, Browser: true}, script(prompted(4), asked(1, command), chose(1, "allow"), ended("call_9", "completed"), answered(4, "end_turn")))
	r.send("go")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events", lines, []string{"user go", "tool_use Bash", "tool_result", "turn_end"})

	r = start(t, agent.Launch{Access: thread.Read}, script(prompted(4), asked(1, command)))
	r.send("go")
	lines, _ = r.untilKind(chat.KindApproval)
	same(t, "events with no browser", lines, []string{"user go", "tool_use Bash", "approval Bash"})
}

func TestReadAllowsAnEditOfAgysOwnFilesOnly(t *testing.T) {
	home := t.TempDir()
	own := filepath.Join(home, ".gemini", "antigravity-cli", "brain", fakeSession)
	if err := os.MkdirAll(own, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(home, filepath.Join(own, "out")); err != nil {
		t.Fatal(err)
	}
	c := &connection{access: thread.Read, home: home, session: session{id: fakeSession}}
	for _, tt := range []struct {
		name, tool, kind, path, location string
		want                             verdict
	}{
		{"its own file", "write_file", "edit", own + "/plan.md", own + "/plan.md", allowed},
		{"another file", "write_file", "edit", home + "/a.txt", home + "/a.txt", refused},
		{"another location", "write_file", "edit", own + "/plan.md", home + "/a.txt", refused},
		{"a path that leaves the folder", "write_file", "edit", own + "/../a.txt", own + "/../a.txt", refused},
		{"a link that leaves the folder", "write_file", "edit", own + "/out/a.txt", own + "/out/a.txt", refused},
		{"an edit by a tool it does not know", "patch", "edit", home + "/a.txt", home + "/a.txt", refused},
		{"a removal", "remove", "delete", home + "/a.txt", home + "/a.txt", refused},
		{"a tool that edits nothing", "look", "other", home + "/a.txt", home + "/a.txt", askOwner},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var asks toolCall
			if err := json.Unmarshal([]byte(fmt.Sprintf(`{"kind":%q,"locations":[{"path":%q}]}`, tt.kind, tt.location)), &asks); err != nil {
				t.Fatal(err)
			}
			made := &call{name: tt.tool, given: readInput(encode(map[string]string{"Path": tt.path}))}
			if got := c.judge(made, asks, options{allow: "allow", deny: "deny"}); got != tt.want {
				t.Errorf("judge = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPlanOnlyIsReadWhateverTheLaunchSays(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Full}, script(prompted(4), asked(1, editCall), chose(1, "deny")), func(c *host.Config) { c.PlanOnly = true })
	if _, mode := r.untilKind(chat.KindMode); mode.Text != "plan" {
		t.Errorf("mode = %q", mode.Text)
	}
	r.send("go")
	r.untilKind(chat.KindToolUse)
	if got := r.untilWrote("", 1); !strings.Contains(got, `"deny"`) {
		t.Errorf("answer = %s", got)
	}
}

// asksForAnEdit is a turn in which agy asks to edit a file, up to the ask.
func asksForAnEdit(prompt int) []string { return script(prompted(prompt), asked(1, editCall)) }

func TestAChangeOfAccessWaitsForTheSession(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, asksForAnEdit(4), env("FAKE_AGY_GATED=1"))
	if err := host.SetMode(r.ctx(), r.socket, "bypassPermissions"); err == nil || !strings.Contains(err.Error(), errAccessEarly.Error()) {
		t.Errorf("SetMode = %v", err)
	}
	r.open()
	r.send("go")
	r.untilKind(chat.KindApproval)
	if got := r.wrote("session/set_mode"); len(got) != 1 {
		t.Errorf("modes = %s", got)
	}
}

func TestARaiseThatFailedNeverCounts(t *testing.T) {
	t.Parallel()
	quick := fast
	quick.accessLimit = 100 * time.Millisecond
	refusal := script(prompted(6), asked(1, editCall), chose(1, "deny"), answered(6, "end_turn"))
	r := start(t, agent.Launch{Access: thread.Read}, script(modeAsked(4), gate, modeSet(4), modeAsked(5), modeSet(5), refusal), waits(quick), env(scriptedModes))
	r.untilKind(chat.KindMode)
	if err := <-r.setMode("bypassPermissions", 2); err == nil || !strings.Contains(err.Error(), errAccessLate.Error()) {
		t.Errorf("SetMode = %v", err)
	}
	r.open()
	if got := r.untilWrote("session/set_mode", 3); !strings.Contains(got, `"plan"`) {
		t.Errorf("then agy gets %s", got)
	}
	r.send("go")
	if lines, _ := r.untilKind(chat.KindToolUse); slices.Contains(lines, "mode bypassPermissions") {
		t.Error("the log has the mode")
	}
}

func TestALowerAccessCountsBeforeAgyAnswers(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Full}, script(modeAsked(4), asksForAnEdit(5), gate, modeSet(4)), env(scriptedModes))
	r.untilKind(chat.KindMode)
	changed := r.setMode("default", 2)
	r.send("go")
	r.untilKind(chat.KindApproval)
	r.open()
	if err := <-changed; err != nil {
		t.Errorf("SetMode = %v", err)
	}
}

func TestALowerAccessEndsARaiseThatWaits(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(modeAsked(4), modeAsked(5), modeSet(4), prompted(6), asked(1, editCall), chose(1, "deny"), modeSet(5)), env(scriptedModes))
	r.untilKind(chat.KindMode)
	raised := r.setMode("bypassPermissions", 2)
	lowered := r.setMode("plan", 3)
	if err := <-raised; err == nil || !strings.Contains(err.Error(), errAccessChanged.Error()) {
		t.Errorf("the raise: %v", err)
	}
	r.send("go")
	if err := <-lowered; err != nil {
		t.Errorf("the lower access: %v", err)
	}
}

func TestAnApprovalIsJudgedByItsOwnRequest(t *testing.T) {
	t.Parallel()
	first := updated(`{"sessionUpdate":"tool_call","toolCallId":"call_9","name":"run_command","kind":"execute","status":"pending","rawInput":{"CommandLine":"gh issue create"}}`)
	r := start(t, agent.Launch{Access: thread.Supervised}, script(prompted(4), first, asked(1, `{"toolCallId":"call_9","name":"run_command","kind":"execute","rawInput":{"CommandLine":"rm -rf x"}}`)[1]))
	r.send("go")
	if _, ask := r.untilKind(chat.KindApproval); !strings.Contains(string(ask.Input), "rm -rf x") {
		t.Errorf("approval = %+v", ask)
	}
}

func TestADaemonsEndOpensATurnThatEnds(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Full}, recorded(t, "daemon"))
	r.send("go")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the prompt's turn", lines, []string{"user go", "tool_use Bash", "message started", "task_start local_bash", "turn_end"})
	lines, _ = r.untilKind(chat.KindTurnEnd)
	same(t, "agy's own turn", lines, []string{"tool_result", "task_end", "message The background task finished with exit code 0 (`finished`).", "turn_end"})
	if !r.idle() {
		t.Error("the host is busy after agy's own turn")
	}
}

func TestADaemonsEndThatAgyNeverTellsOfEnds(t *testing.T) {
	t.Parallel()
	quick := fast
	quick.silence = 100 * time.Millisecond
	daemon := recorded(t, "daemon")
	r := start(t, agent.Launch{Access: thread.Full}, daemon[:len(daemon)-2], waits(quick))
	r.send("go")
	r.untilKind(chat.KindTurnEnd)
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "agy's own turn", lines, []string{"tool_result", "task_end", "turn_end"})
}

// ownTurn is a turn of a prompt, after which agy goes on by itself with steps.
func ownTurn(steps ...any) []string {
	return script(append([]any{replied(4, 1, "OK"), said(2, "By the way"), replyEnded()}, steps...)...)
}

func (r *run) untilOwnTurn() {
	r.t.Helper()
	r.send("go")
	r.untilKind(chat.KindTurnEnd)
}

func TestADaemonThatAgyStartsInItsOwnTurnDoesNotKeepIt(t *testing.T) {
	t.Parallel()
	daemon := strings.Replace(commandCall("serve"), `"CommandLine"`, `"IsDaemon":true,"CommandLine"`, 1)
	r := start(t, agent.Launch{}, ownTurn(called(daemon), said(3, "Started"), replyEnded()))
	r.untilOwnTurn()
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events", lines, []string{"message By the way", "tool_use Bash", "message Started", "task_start local_bash", "turn_end"})
}

func TestADenialInAgysOwnTurn(t *testing.T) {
	t.Parallel()
	denial := script(asked(1, commandCall("ls")), chose(1, "deny"), ended("call_9", "failed"))
	r := start(t, agent.Launch{Access: thread.Supervised}, ownTurn(denial, replied(5, 3, "Not that")))
	r.untilOwnTurn()
	_, ask := r.untilKind(chat.KindApproval)
	r.answer(ask.ID, false, "not that")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events", lines, []string{"answer deny", "tool_result failed", "message Not that", "turn_end"})
	same(t, "prompts", r.prompts(), []string{"go", "not that"})

	r = start(t, agent.Launch{Access: thread.Supervised}, ownTurn(denial))
	r.untilOwnTurn()
	_, ask = r.untilKind(chat.KindApproval)
	r.answer(ask.ID, false, "")
	lines, _ = r.untilKind(chat.KindTurnEnd)
	same(t, "events with no reason", lines, []string{"answer deny", "tool_result failed", "turn_end"})
}

func TestASilentCommandKeepsAgysOwnTurn(t *testing.T) {
	t.Parallel()
	quick := fast
	quick.silence, quick.promptSilence = 300*time.Millisecond, 300*time.Millisecond
	r := start(t, agent.Launch{}, ownTurn(called(commandCall("sleep 9")), paused(1000), ended("call_9", "completed"), said(3, "Done"), replyEnded()), waits(quick))
	r.untilOwnTurn()
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events", lines, []string{"message By the way", "tool_use Bash", "tool_result", "message Done", "turn_end"})
}

func TestAWorkingSubagentKeepsAgysOwnTurn(t *testing.T) {
	t.Parallel()
	quick := fast
	quick.silence = 3 * time.Second
	started := script(called(`{"toolCallId":"call_1","name":"invoke_subagent","kind":"other","rawInput":{}}`), ended("call_1", "completed"), replyEnded())
	work := strings.Replace(commandCall("ls"), "call_9", "child:call_9", 1)
	r := start(t, agent.Launch{}, ownTurn(started, paused(500), called(work), ended("child:call_9", "completed"), said(3, "Done"), replyEnded()), waits(quick))
	r.untilOwnTurn()
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events", lines, []string{"message By the way", "tool_use Agent", "tool_result", "tool_use Bash of call_1", "tool_result of call_1", "message Done", "task_end", "turn_end"})
}

func TestAMessageJoinsAgysOwnTurn(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Full}, script(replied(4, 1, "OK"), said(2, "By the way"), replied(5, 3, "Yes")))
	r.send("go")
	r.untilKind(chat.KindTurnEnd)
	r.untilKind(chat.KindDelta)
	r.send("and?")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	if want := []string{"queued and?", "user and?", "message By the way", "message Yes", "turn_end"}; !slices.Equal(lines, want) {
		same(t, "events", lines, want)
	}
}

func TestAStopEndsTheDaemonsAndLeavesAnIdleAgyAlone(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Full}, script(recorded(t, "daemon-running"), prompted(5), cancelled(), ended("call_1", "failed"), answered(5, "cancelled")))
	r.send("go")
	r.untilKind(chat.KindTurnEnd)
	r.interrupt()
	r.send("again")
	r.until(func(e chat.Event) bool { return e.Kind == chat.KindUser })
	r.interrupt()
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events", lines, []string{"interrupt", "task_end failed stopped", "tool_result failed", "turn_end failed"})
	if got := r.wrote("session/cancel"); len(got) != 1 {
		t.Errorf("cancels = %s", got)
	}
}

func TestAPlanIsAReply(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Read}, recorded(t, "plan"))
	r.send("go")
	var messages []chat.Event
	lines, _ := r.until(func(e chat.Event) bool {
		if e.Kind == chat.KindMessage {
			messages = append(messages, e)
		}
		return e.Kind == chat.KindTurnEnd
	})
	if len(messages) != 2 || !strings.HasPrefix(messages[0].Text, "## Goal Description") || !strings.HasSuffix(messages[1].Text, "I'll make the edit.") {
		t.Fatalf("messages = %+v", messages)
	}
	if want := "11111111-0000-4000-8000-000000000005"; messages[1].UUID != want {
		t.Errorf("uuid = %q, want %q", messages[1].UUID, want)
	}
	if got := []string{lines[1], lines[2]}; !slices.Equal(got, []string{"tool_use Read", "tool_result"}) || len(lines) != 6 {
		t.Errorf("events:\n%s", strings.Join(lines, "\n"))
	}
}

func TestQuestionsAreAsked(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Full}, recorded(t, "questions"))
	r.send("go")
	before, ask := r.untilKind(chat.KindApproval)
	same(t, "before the answer", before, []string{"user go", "tool_use AskUserQuestion", "approval AskUserQuestion"})
	var input map[string]any
	if err := json.Unmarshal(ask.Input, &input); err != nil {
		t.Fatal(err)
	}
	input["answers"] = map[string]string{"Which fruits?": "Apple, green, Fig, Plum", "Size?": "Large"}
	if err := host.AnswerWith(r.ctx(), r.socket, ask.ID, encode(input)); err != nil {
		t.Fatal(err)
	}
	after, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "after it", after, []string{"answer allow", "tool_result", "message Fruits: Apple, green; Fig; Plum | Size: Large", "turn_end"})
}

func TestADeniedQuestionGetsTheReasonAsItsAnswer(t *testing.T) {
	t.Parallel()
	question := recorded(t, "question")
	i := slices.IndexFunc(question, func(s string) bool { return strings.HasPrefix(s, `{"dir":"out","msg":{"id":"1"`) })
	question[i] = `{"dir":"out","msg":{"id":"1","result":{"action":"accept","content":{"q1_other":"neither"}}}}`
	r := start(t, agent.Launch{Access: thread.Supervised}, question)
	r.send("go")
	_, ask := r.untilKind(chat.KindApproval)
	r.answer(ask.ID, false, "neither")
	r.untilKind(chat.KindTurnEnd)
	same(t, "prompts", r.prompts(), []string{"go"})
}

func TestAFormThatIsNoQuestionIsDeclined(t *testing.T) {
	t.Parallel()
	form := `{"dir":"in","msg":{"id":"1","method":"elicitation/create","params":{"toolCallId":"call_1","mode":"form","requestedSchema":{"type":"object","properties":{"age":{"type":"integer","title":"Age?"}}}}}}`
	r := start(t, agent.Launch{Access: thread.Full}, script(prompted(4), form, `{"dir":"out","msg":{"id":"1","result":{"action":"decline"}}}`, answered(4, "end_turn")))
	r.send("go")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events", lines, []string{"user go", "turn_end"})
	if !strings.Contains(r.echo.String(), "host: agy's question is declined: the field age is no question") {
		t.Errorf("the pane says nothing:\n%s", r.echo)
	}
}

func TestFormAnswers(t *testing.T) {
	schema := func(fields string) json.RawMessage { return json.RawMessage(`{"properties":{` + fields + `}}`) }
	other := func(field string) string { return `,"` + field + `_other":{"type":"string","title":"Other"}` }
	one := `"q1":{"type":"string","title":"A?","oneOf":[{"const":"1","title":"Red"},{"const":"2","title":"Red, dark"}]}`
	several := `"q1":{"type":"array","title":"A?","items":{"anyOf":[{"const":"1","title":"Red"},{"const":"2","title":"Red, dark"}]}}`
	free := `"q1":{"type":"string","title":"A?"}`
	for _, tt := range []struct {
		name, fields, answer string
		want                 string
	}{
		{"a choice", one, "Red", `{"q1":"1"}`},
		{"a choice with a comma", one + other("q1"), "Red, dark", `{"q1":"2"}`},
		{"own words that start as a choice", one + other("q1"), "Red, but light", `{"q1_other":"Red, but light"}`},
		{"several and own words", several + other("q1"), "Red, dark, Red, Blue, navy", `{"q1":["2","1"],"q1_other":"Blue, navy"}`},
		{"a free answer", free, "whatever", `{"q1":"whatever"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, err := readForm(schema(tt.fields))
			if err != nil {
				t.Fatal(err)
			}
			got := f.accept(encode(map[string]any{"answers": map[string]string{"A?": tt.answer}}))
			if want := `{"action":"accept","content":` + tt.want + `}`; string(encode(got)) != want {
				t.Errorf("accept = %s, want %s", encode(got), want)
			}
		})
	}
	f, err := readForm(schema(strings.ReplaceAll(free, "q1", "q10") + "," + strings.ReplaceAll(strings.ReplaceAll(free, "q1", "q2"), "A?", "B?")))
	if err != nil || f.questions[0].field != "q2" {
		t.Errorf("questions = %+v, %v", f, err)
	}
	for name, fields := range map[string]string{"no question": "", "two of one text": free + "," + strings.ReplaceAll(free, "q1", "q2"), "no text": `"q1":{"type":"string"}`} {
		if f, err := readForm(schema(fields)); err == nil {
			t.Errorf("%s: readForm = %+v", name, f)
		}
	}
}

func TestASubagentsWorkShowsUnderItsCall(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, recorded(t, "subagent"))
	r.send("go")
	before, ask := r.untilKind(chat.KindApproval)
	same(t, "before the answer", before, []string{
		"user go", "tool_use Agent", "tool_result", "message I started a subagent to run `touch sub.txt` and reply `DONE`. Waiting for its response.",
		"tool_use Bash of call_1", "approval Bash of call_1",
	})
	r.answer(ask.ID, true, "")
	after, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "after it", after, []string{"answer allow", "tool_result of call_1", "message The subagent replied: DONE", "task_end", "turn_end"})
}

func TestTheThreadHearsWhyItsSubagentsCallWasDeniedAtOnce(t *testing.T) {
	t.Parallel()
	recording := recorded(t, "subagent")
	i := slices.IndexFunc(recording, func(s string) bool { return strings.HasPrefix(s, `{"dir":"out","msg":{"id":"1"`) })
	r := start(t, agent.Launch{Access: thread.Supervised}, script(recording[:i], chose(1, "deny"), prompted(5), answered(4, "end_turn"),
		prompted(6), answered(5, "end_turn"), said(9, "Neither"), replyEnded(), answered(6, "end_turn")))
	r.send("go")
	_, ask := r.untilKind(chat.KindApproval)
	r.answer(ask.ID, false, "not that")
	r.send("and?")
	r.untilKind(chat.KindTurnEnd)
	same(t, "prompts", r.prompts()[1:], []string{"not that", "and?"})
}

func TestAStopEndsTheSubagents(t *testing.T) {
	t.Parallel()
	recording := recorded(t, "subagent")
	i := slices.IndexFunc(recording, func(s string) bool { return strings.HasPrefix(s, `{"dir":"out","msg":{"id":"1"`) })
	r := start(t, agent.Launch{Access: thread.Supervised}, script(recording[:i], cancelled(), answered(4, "cancelled")))
	r.send("go")
	r.untilKind(chat.KindApproval)
	r.interrupt()
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events", lines, []string{"interrupt", "cancel", "task_end failed stopped", "turn_end failed"})
	if !r.idle() {
		t.Error("the host is busy after the stop")
	}
}

func TestSubagentsThatCannotBeToldApartShowAsTheThreads(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Full}, recorded(t, "subagents"))
	r.send("go")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	for _, l := range lines {
		if strings.Contains(l, " of ") {
			t.Errorf("%q names a subagent", l)
		}
	}
	if n := strings.Count(strings.Join(lines, "\n"), "tool_use Bash"); n != 2 {
		t.Errorf("%d commands, want 2:\n%s", n, strings.Join(lines, "\n"))
	}
}

func TestTheHostAllowsAnOrchestratorTool(t *testing.T) {
	t.Parallel()
	recording := recorded(t, "mcp")
	for i := range recording {
		recording[i] = strings.ReplaceAll(recording[i], agytest.Server+"_echo", agytest.Server+"_threads")
	}
	r := start(t, agent.Launch{Access: thread.Supervised, MCPConfig: mcpConfig(t)}, recording)
	r.send("go")
	var use chat.Event
	lines, _ := r.until(func(e chat.Event) bool {
		if e.Kind == chat.KindToolUse {
			use = e
		}
		return e.Kind == chat.KindTurnEnd
	})
	if slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "approval") }) {
		t.Errorf("the owner is asked:\n%s", strings.Join(lines, "\n"))
	}
	if use.Tool != "mcp__orchestrator__threads" || string(use.Input) != `{"text":"ping"}` {
		t.Errorf("tool_use = %+v", use)
	}
}

func TestTranslate(t *testing.T) {
	const own = "orchestrator-1a2b3c4d"
	c := &connection{server: own}
	for _, tt := range []struct{ name, input, tool, want string }{
		{"run_command", `{"CommandLine":"ls","toolSummary":"List"}`, "Bash", `{"command":"ls","description":"List"}`},
		{"read_file", `{"Path":"/a","StartLine":3,"EndLine":5}`, "Read", `{"file_path":"/a","limit":3,"offset":3}`},
		{"write_file", `{"Path":"/a","Content":"x"}`, "Write", `{"content":"x","file_path":"/a"}`},
		{"edit_file", `{"Path":"/a","Target":"x","Replacement":"y"}`, "Edit", `{"file_path":"/a","new_string":"y","old_string":"x"}`},
		{"edit_file", `{"Path":"/a","Edits":[{"Target":"x","Replacement":"y"}]}`, "MultiEdit", `{"edits":[{"old_string":"x","new_string":"y"}],"file_path":"/a"}`},
		{"search_web", `{"query":"q"}`, "WebSearch", `{"query":"q"}`},
		{"schedule", `{"a":1,"toolSummary":"s"}`, "schedule", `{"a":1}`},
		{"mcp_" + own + "_note", `{"text":"x","toolSummary":"s"}`, "mcp__orchestrator__note", `{"text":"x"}`},
		{"call_mcp_tool", `{"ServerName":"` + own + `","ToolName":"note","Arguments":{"text":"x"}}`, "mcp__orchestrator__note", `{"text":"x"}`},
		{"mcp_browser_open", `{}`, "mcp__browser__open", `{}`},
		{"mcp_orchestrator_note", `{}`, "mcp_orchestrator__note", `{}`},
		{"mcp__orchestrator__note", `{}`, "mcp_orchestrator__note", `{}`},
		{"call_mcp_tool", `{"ServerName":"orchestrator","ToolName":"note","Arguments":{}}`, "mcp_orchestrator__note", `{}`},
		{"call_mcp_tool", `{"ServerName":"orchestrator__x","ToolName":"note","Arguments":{}}`, "mcp_orchestrator__x__note", `{}`},
	} {
		tool, input := c.translate(tt.name, readInput(json.RawMessage(tt.input)))
		if tool != tt.tool || string(input) != tt.want {
			t.Errorf("translate(%s) = %s %s, want %s %s", tt.name, tool, input, tt.tool, tt.want)
		}
		if name := (Provider{}).OrchestratorTool(tool); (name != "") != strings.Contains(tt.name+tt.input, own) {
			t.Errorf("OrchestratorTool(%s) = %q", tool, name)
		}
	}
}

func TestImagesComeBeforeTheText(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, replied(4, 1, "Red"))
	picture := filepath.Join(t.TempDir(), "a.png")
	if err := os.WriteFile(picture, []byte("\x89PNG\r\n\x1a\n0000"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := host.SendMessage(r.ctx(), r.socket, host.Message{Text: "colour?", Files: []string{picture}}); err != nil {
		t.Fatal(err)
	}
	r.untilKind(chat.KindTurnEnd)
	if got := r.wrote("session/prompt")[0]; !strings.Contains(got, `"prompt":[{"type":"image","mimeType":"image/png","data":"iVBORw0KGgowMDAw"},{"type":"text","text":"colour?"}]`) {
		t.Errorf("prompt = %s", got)
	}
}

func TestTooManyImagesAreRefused(t *testing.T) {
	t.Parallel()
	r := connect(t)
	data := base64.StdEncoding.EncodeToString(make([]byte, maxImages/2+1))
	err := r.conn.Send(agent.Message{ID: "m", Images: []agent.Image{{Mime: "image/png", Data: data}, {Mime: "image/png", Data: data}}})
	if err != errImages {
		t.Errorf("Send = %v", err)
	}
	if e := <-r.events; e != "dropped m" {
		t.Errorf("first %q", e)
	}
	if e := <-r.events; !strings.HasPrefix(e, "turn_end") {
		t.Errorf("then %q", e)
	}
}

// direct is a connection with no host around it, for what the host does not let through. The events come as lines.
type direct struct {
	conn   agent.Connection
	events chan string
}

func (d *direct) Event(e chat.Event) {
	if l := lineOf(e); l != "" {
		d.events <- l
	}
}
func (d *direct) Taken(string)         {}
func (d *direct) Joins(string) bool    { return true }
func (d *direct) Dropped(ids []string) { d.events <- "dropped " + strings.Join(ids, " ") }
func (d *direct) Ended()               {}

func connect(t *testing.T, steps ...string) *direct {
	t.Helper()
	dir := t.TempDir()
	play := filepath.Join(dir, "script.jsonl")
	if err := os.WriteFile(play, []byte(strings.Join(steps, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	d := &direct{events: make(chan string, 64)}
	conn, err := fast.Connect(ctx, agent.Start{
		Dir: dir, Argv: []string{os.Args[0], "-test.run=^TestHelperFakeAgy$"}, Echo: io.Discard, StopGrace: time.Second, PlanOnly: true,
		Env: append(os.Environ(), "FAKE_AGY_SCRIPT="+play, "FAKE_AGY_RECORD="+filepath.Join(dir, "record.jsonl")),
	}, d)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	d.conn = conn
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn.Wait()
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return d
}

func TestWhatTheConnectionRefuses(t *testing.T) {
	t.Parallel()
	conn := connect(t).conn
	if err := conn.SetAccess(thread.Supervised, func(error) { t.Error("done was called") }); err != errPlanOnly {
		t.Errorf("SetAccess = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := conn.SetOptions(ctx, map[string]any{"fastMode": true}); err == nil {
		t.Error("SetOptions takes Claude's key")
	}
	if err := conn.SetOptions(ctx, Provider{}.EffortSettings("low")); err != nil {
		t.Errorf("SetOptions = %v", err)
	}
	_, files := conn.RewindFiles(ctx, "m", true)
	_, usage := conn.Usage(ctx)
	for _, err := range []error{files, usage} {
		if _, ok := err.(*agent.Unsupported); !ok {
			t.Errorf("%v is no Unsupported", err)
		}
	}
}

func TestLinesTheConnectionDoesNotKnow(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, script(prompted(4),
		`{"dir":"raw","text":"warning: not JSON"}`,
		`{"dir":"in","msg":{"method":"session/news","params":{}}}`,
		`{"dir":"in","msg":{"id":"7","method":"fs/read_text_file","params":{}}}`,
		`{"dir":"out","msg":{"id":"7","error":{"code":-32601,"message":"Method not found: fs/read_text_file"}}}`,
		answered(4, "end_turn")))
	r.send("go")
	r.untilKind(chat.KindTurnEnd)
	if !strings.Contains(r.echo.String(), "warning: not JSON") {
		t.Errorf("the pane does not show the line:\n%s", r.echo)
	}
}

func TestCommandsAreTold(t *testing.T) {
	t.Parallel()
	list := updated(`{"sessionUpdate":"available_commands_update","availableCommands":[{"name":"goal","description":"Run on"},{"name":"plan","description":"Plan","input":{"hint":"task"}}]}`)
	r := start(t, agent.Launch{}, script(list, list, replied(4, 1, "OK")))
	_, commands := r.untilKind(chat.KindCommands)
	if want := `[{"name":"goal","description":"Run on","argumentHint":""},{"name":"plan","description":"Plan","argumentHint":"task"}]`; string(commands.Input) != want {
		t.Errorf("commands = %s", commands.Input)
	}
	r.send("go")
	r.until(func(e chat.Event) bool {
		if e.Kind == chat.KindCommands {
			t.Error("the same list came twice")
		}
		return e.Kind == chat.KindTurnEnd
	})
}

func TestThinkingIsShown(t *testing.T) {
	t.Parallel()
	thought := updated(`{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"Hm."},"messageId":"step-1"}`)
	r := start(t, agent.Launch{}, script(prompted(4), thought, said(1, "OK"), replyEnded(), answered(4, "end_turn")))
	r.send("go")
	if _, live := r.untilKind(chat.KindThinking); live.Text != "Hm." || live.ID != "step-1" {
		t.Errorf("thinking = %+v", live)
	}
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "events", lines, []string{"thought Hm.", "message OK", "turn_end"})
}

// An agy that does not read its input while it writes must not stop the connection from reading: the two would wait on
// each other for ever.
func TestAnAgyThatDoesNotReadIsStillHeard(t *testing.T) {
	t.Parallel()
	steps := script(prompted(4), `{"dir":"deaf"}`)
	// The answers name the ids of the asks, so 100 of them fill the pipe.
	long := strings.Repeat("x", 4096)
	for i := range 100 {
		call := strings.Replace(editCall, "call_9", fmt.Sprintf("call_%d", i), 1)
		steps = append(steps, strings.Replace(asked(i, call)[1], `"id":"`, `"id":"`+long, 1))
	}
	steps = script(steps, said(1, "OK"), `{"dir":"hear"}`, answered(4, "end_turn"))
	r := start(t, agent.Launch{Access: thread.Full}, steps)
	r.send("go")
	r.untilKind(chat.KindTurnEnd)
}

func TestTheEndOfAgyInATurnIsNoReply(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Full}, script(prompted(4), said(1, "Hm"), `{"dir":"term"}`, answered(4, "end_turn")))
	r.send("go")
	r.untilKind(chat.KindDelta)
	r.stop()
	lines, _ := r.untilKind(chat.KindExit)
	same(t, "events", lines, []string{"message Hm", "exit"})
}
