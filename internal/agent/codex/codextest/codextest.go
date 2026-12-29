// Package codextest is a fake codex, for the tests of the connection and of the app. It plays turns of the real codex
// 0.180.0, which testdata holds, and steps that a test writes.
package codextest

import (
	"bufio"
	"bytes"
	"cmp"
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	// Thread is the id of the thread that a fake with a script opens.
	Thread = "22222222-2222-7222-8222-222222222222"
	// Server is the orchestrator server's name in testdata, for which a fake with no script writes the one it was given.
	Server = "orchestrator-00000000"
	// Models is the answer to model/list: the two models of a free account, one that is hidden and one with the level of
	// turns that go on for days.
	Models = `{"data":[` +
		`{"id":"gpt-5.6-luna","model":"gpt-5.6-luna","displayName":"GPT-5.6-Luna","hidden":false,"isDefault":false,"defaultReasoningEffort":"low","supportedReasoningEfforts":[{"reasoningEffort":"low"},{"reasoningEffort":"medium"},{"reasoningEffort":"high"}]},` +
		`{"id":"gpt-6-luna","model":"gpt-6-luna","displayName":"GPT-6-Luna","hidden":false,"isDefault":true,"defaultReasoningEffort":"medium","supportedReasoningEfforts":[{"reasoningEffort":"low"},{"reasoningEffort":"medium"},{"reasoningEffort":"high"},{"reasoningEffort":"xhigh"},{"reasoningEffort":"max"},{"reasoningEffort":"persistent"}]},` +
		`{"id":"gpt-6-review","model":"gpt-6-review","displayName":"GPT-6-Review","hidden":true,"isDefault":false,"defaultReasoningEffort":"low","supportedReasoningEfforts":[{"reasoningEffort":"low"}]}],"nextCursor":null}`
	// Limits is the answer to account/rateLimits/read of a free account: one window of 30 days.
	Limits = `{"rateLimits":{"limitId":"codex","limitName":null,"primary":{"usedPercent":25,"windowDurationMins":43200,"resetsAt":4102444800},"secondary":null},` +
		`"rateLimitsByLimitId":{"codex":{"limitId":"codex","limitName":null,"primary":{"usedPercent":25,"windowDurationMins":43200,"resetsAt":4102444800},"secondary":null}}}`
)

// step is one line of a fake codex's script. out is a line the client wrote, and in a line codex wrote; gate
// waits until the test opens it, none fails when the client wrote a request that no step has taken, and exit ends codex
// with Code.
type step struct {
	Dir  string `json:"dir"`
	Msg  Msg    `json:"msg"`
	Code int    `json:"code"`
}

// Msg is a line of JSON-RPC.
type Msg map[string]json.RawMessage

func (m Msg) Method() string {
	var s string
	_ = json.Unmarshal(m["method"], &s)
	return s
}

//go:embed testdata
var testdata embed.FS

// Recorded is the script that testdata keeps under name.
func Recorded(name string) ([]string, error) {
	data, err := testdata.ReadFile("testdata/" + name + ".jsonl")
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n"), nil
}

type fakeCodex struct {
	out sync.Mutex
	// opened is closed once the client has its thread.
	opened chan struct{}
	// asked are the client's requests that no part of the handshake answers, and replies its answers by request id.
	asked   chan Msg
	mu      sync.Mutex
	replied *sync.Cond
	replies map[string]Msg
	// ids are the client's ids of the script's requests, and messages the ids the client gave the script's messages.
	ids      map[string]json.RawMessage
	messages map[string]string
	// thread is the open thread, and server the name of the orchestrator server it was given.
	thread, server string
	// turns are the ones that the conversation of a fake with no script holds.
	turns []turn
}

// Run is codex in a process that has FAKE_CODEX_RECORD set, the file it keeps the client's lines in, and nothing in any
// other. It answers the handshake and then follows the steps in the file FAKE_CODEX_SCRIPT, whose requests the client must
// send in their order, with the parameters a step names. It does not return.
//
// With no script it answers each message in its own way: one that names a recorded turn with that turn, "keep working"
// with a turn that lasts until it is stopped, "wait for more" with one that ends after its answer to a message that joins
// it, "say nothing" with no reply, "what was said" with the messages its conversation holds, and any other with
// "You said: " and its text. An answer takes 100 tokens in and 10 out. It keeps its conversations in CODEX_HOME, so that
// another process can go on with one, fork it or list what it holds, and fails when that is not set.
// FAKE_CODEX_REVERT is what becomes of a thread/revert: "exit" ends codex, "hang" gives no answer, and an error is the
// answer, each once the turns are gone, or with "keep " before it while the conversation still holds them.
//
// FAKE_CODEX_MODELS is its answer to model/list, a JSON object with one for each cursor, and FAKE_CODEX_LIMITS the one to
// account/rateLimits/read.
//
// FAKE_CODEX_VERSION is its version, FAKE_CODEX_ACCOUNT its answer to account/read, FAKE_CODEX_REFUSES a method with the
// error it gets, FAKE_CODEX_SILENT keeps it from answering initialize, FAKE_CODEX_LAST is an in step
// that it plays at SIGTERM, and FAKE_CODEX_GATED has the answer to initialize wait at the gate, which
// the test opens by making the file FAKE_CODEX_GATE.
func Run() {
	if os.Getenv("FAKE_CODEX_RECORD") == "" {
		return
	}
	f := &fakeCodex{opened: make(chan struct{}), asked: make(chan Msg, 1024), replies: map[string]Msg{}, ids: map[string]json.RawMessage{}, messages: map[string]string{}}
	f.replied = sync.NewCond(&f.mu)
	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGTERM)
	go func() {
		<-term
		if last := os.Getenv("FAKE_CODEX_LAST"); last != "" {
			var s step
			_ = json.Unmarshal([]byte(last), &s)
			f.send(s.Msg)
		}
		os.Exit(0)
	}()
	if !scripted() && os.Getenv("CODEX_HOME") == "" {
		fail("CODEX_HOME is not set")
	}
	go f.read()
	<-f.opened
	if !scripted() {
		f.converse()
	}
	data, err := os.ReadFile(os.Getenv("FAKE_CODEX_SCRIPT"))
	if err != nil {
		fail("%v", err)
	}
	for _, s := range steps(string(data)) {
		f.play(s)
	}
	select {}
}

func scripted() bool { return os.Getenv("FAKE_CODEX_SCRIPT") != "" }

func steps(script string) (steps []step) {
	for line := range strings.Lines(script) {
		var s step
		if err := json.Unmarshal([]byte(line), &s); err != nil {
			fail("script: %v", err)
		}
		steps = append(steps, s)
	}
	return steps
}

// Failed is the file beside the record in which the fake says why it gave up.
func Failed(record string) string { return record + ".failed" }

func fail(format string, args ...any) {
	why := fmt.Sprintf("fake codex: "+format+"\n", args...)
	fmt.Fprint(os.Stderr, why)
	_ = os.WriteFile(Failed(os.Getenv("FAKE_CODEX_RECORD")), []byte(why), 0o600)
	os.Exit(3)
}

func (f *fakeCodex) print(line []byte) {
	f.out.Lock()
	defer f.out.Unlock()
	os.Stdout.Write(append(line, '\n'))
}

// send writes m as codex does, which leaves the version of JSON-RPC out.
func (f *fakeCodex) send(m Msg) {
	line, _ := json.Marshal(m)
	f.print(line)
}

// play runs one step. It waits for what the client is to write, and any other line in its place is a failure.
func (f *fakeCodex) play(s step) {
	switch s.Dir {
	case "gate":
		waitForGate()
	case "none":
		if len(f.asked) > 0 {
			fail("the client wrote %s too soon", (<-f.asked).Method())
		}
	case "exit":
		os.Exit(s.Code)
	case "in":
		if s.Msg.Method() == "" {
			s.Msg["id"] = f.ids[string(s.Msg["id"])]
		}
		line, _ := json.Marshal(s.Msg)
		for script, client := range f.messages {
			line = bytes.ReplaceAll(line, []byte(`"clientId":"`+script+`"`), []byte(`"clientId":"`+client+`"`))
		}
		f.print(line)
	case "out":
		if s.Msg.Method() == "" {
			f.answered(s.Msg)
			return
		}
		f.took(<-f.asked, s)
	default:
		fail("no step %q", s.Dir)
	}
}

// took checks that got is the request of the step.
func (f *fakeCodex) took(got Msg, s step) {
	if got.Method() != s.Msg.Method() {
		fail("got %s, want %s", got.Method(), s.Msg.Method())
	}
	f.ids[string(s.Msg["id"])] = got["id"]
	f.compare(got.Method(), params(got), params(s.Msg))
}

func params(m Msg) Msg {
	var p Msg
	_ = json.Unmarshal(m["params"], &p)
	return p
}

// compare wants each parameter of want in got, and learns the id the client gave the message.
func (f *fakeCodex) compare(method string, got, want Msg) {
	for key, value := range want {
		if key == "clientUserMessageId" {
			var script, client string
			_ = json.Unmarshal(value, &script)
			_ = json.Unmarshal(got[key], &client)
			if known, ok := f.messages[script]; ok && known != client {
				fail("%s has the message %s, want %s", method, client, script)
			}
			f.messages[script] = client
			continue
		}
		if !sameJSON(got[key], value) {
			fail("%s has %s %s, want %s", method, key, got[key], value)
		}
	}
}

// answered waits for the client's answer to a request of codex's.
func (f *fakeCodex) answered(want Msg) {
	id := string(want["id"])
	f.mu.Lock()
	defer f.mu.Unlock()
	for f.replies[id] == nil {
		f.replied.Wait()
	}
	if got := f.replies[id]; !sameJSON(got["result"], want["result"]) || !sameJSON(got["error"], want["error"]) {
		fail("answer to %s is %s%s, want %s%s", id, got["result"], got["error"], want["result"], want["error"])
	}
	delete(f.replies, id)
}

func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	_ = json.Unmarshal(a, &x)
	_ = json.Unmarshal(b, &y)
	return reflect.DeepEqual(x, y)
}

// waitForGate waits until the test opens the gate, and closes it again.
func waitForGate() {
	for os.Remove(os.Getenv("FAKE_CODEX_GATE")) != nil {
		time.Sleep(time.Millisecond)
	}
}

// read keeps every line of the client's in the record and answers the handshake.
func (f *fakeCodex) read() {
	record, err := os.OpenFile(os.Getenv("FAKE_CODEX_RECORD"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		fail("%v", err)
	}
	in := bufio.NewReader(os.Stdin)
	for {
		line, err := in.ReadBytes('\n')
		if err != nil {
			os.Exit(0)
		}
		record.Write(line)
		var m Msg
		if err := json.Unmarshal(line, &m); err != nil {
			fail("the client wrote %s", line)
		}
		f.take(m)
	}
}

func (f *fakeCodex) take(m Msg) {
	method := m.Method()
	if refused := os.Getenv("FAKE_CODEX_REFUSES"); strings.HasPrefix(refused, method+" ") {
		f.send(Msg{"id": m["id"], "error": json.RawMessage(strings.TrimPrefix(refused, method+" "))})
		return
	}
	switch method {
	case "":
		f.mu.Lock()
		f.replies[string(m["id"])] = m
		f.replied.Broadcast()
		f.mu.Unlock()
	case "initialize":
		if os.Getenv("FAKE_CODEX_SILENT") != "" {
			return
		}
		if os.Getenv("FAKE_CODEX_GATED") != "" {
			waitForGate()
		}
		version := cmp.Or(os.Getenv("FAKE_CODEX_VERSION"), "0.180.0")
		f.send(Msg{"id": m["id"], "result": json.RawMessage(`{"userAgent":"orchestrator/` + version + ` (Mac OS 26.7.3; arm64) xterm (orchestrator; 1)","platformOs":"macos"}`)})
	case "initialized":
	case "account/read":
		account := cmp.Or(os.Getenv("FAKE_CODEX_ACCOUNT"), `{"account":{"type":"chatgpt","email":"owner@example.invalid","planType":"free"},"requiresOpenaiAuth":true}`)
		f.send(Msg{"id": m["id"], "result": json.RawMessage(account)})
	case "model/list":
		pages := map[string]json.RawMessage{"": json.RawMessage(Models)}
		if set := os.Getenv("FAKE_CODEX_MODELS"); set != "" {
			clear(pages)
			_ = json.Unmarshal([]byte(set), &pages)
		}
		var cursor string
		_ = json.Unmarshal(params(m)["cursor"], &cursor)
		f.send(Msg{"id": m["id"], "result": pages[cursor]})
	case "account/rateLimits/read":
		f.send(Msg{"id": m["id"], "result": json.RawMessage(cmp.Or(os.Getenv("FAKE_CODEX_LIMITS"), Limits))})
	case "thread/start", "thread/resume", "thread/fork":
		f.open(m)
	default:
		if method == "thread/items/list" && f.thread == "" && !scripted() {
			var thread string
			_ = json.Unmarshal(params(m)["threadId"], &thread)
			f.turns, _ = turnsOf(thread)
			f.list(m)
			return
		}
		f.asked <- m
	}
}

// open answers a request that opens a thread. The real codex, too, knows only the threads that have had a message.
func (f *fakeCodex) open(m Msg) {
	var p struct {
		Thread   string `json:"threadId"`
		LastTurn string `json:"lastTurnId"`
		Model    string `json:"model"`
		Config   struct {
			Servers map[string]json.RawMessage `json:"mcp_servers"`
		} `json:"config"`
	}
	_ = json.Unmarshal(m["params"], &p)
	f.thread = cmp.Or(p.Thread, Thread)
	switch {
	case scripted() && p.LastTurn != "":
		f.thread = Thread
	case scripted():
	case p.Thread == "":
		f.thread = newID()
	default:
		var held bool
		if f.turns, held = turnsOf(p.Thread); !held {
			f.refuse(m, "no rollout found for thread id "+p.Thread)
			return
		}
		if p.LastTurn == "" {
			break
		}
		last := f.indexOf(p.LastTurn)
		if last < 0 {
			f.refuse(m, "turn not found: "+p.LastTurn)
			return
		}
		if f.turns[last].Runs {
			f.refuse(m, fmt.Sprintf("lastTurnId '%s' identifies an in-progress turn", p.LastTurn))
			return
		}
		f.thread, f.turns = newID(), f.turns[:last+1]
		f.keep()
	}
	for name := range p.Config.Servers {
		f.server = name
	}
	f.send(Msg{"id": m["id"], "result": json.RawMessage(fmt.Sprintf(`{"thread":{"id":%q},"model":%q}`, f.thread, cmp.Or(p.Model, "gpt-6-luna")))})
	close(f.opened)
}
