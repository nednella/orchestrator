// Package agytest is a fake agy, for the tests of the connection and of the app. It plays sessions of the real agy, which
// testdata holds.
package agytest

import (
	"bufio"
	"bytes"
	"cmp"
	"crypto/rand"
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	// Session is the id of the session a fake that follows a script starts.
	Session = "11111111-1111-4111-8111-111111111111"
	// Server is the orchestrator server's name in testdata, for which the fake writes the one it was given.
	Server = "orchestrator-1a2b3c4d"
)

// step is one line of a fake agy's script. A recorded session of the real agy has steps with dir out, a line the client
// wrote, and in, a line agy wrote. wait waits Ms, gate waits until the test opens it, term waits for SIGTERM, raw writes
// Text as it is, and between deaf and hear the fake does not read its input. join takes Count prompts into the turn of the
// prompt Msg names, and stop waits until that turn is stopped.
type step struct {
	Dir   string `json:"dir"`
	Msg   Msg    `json:"msg"`
	Ms    int    `json:"ms,omitempty"`
	Text  string `json:"text,omitempty"`
	Count int    `json:"count,omitempty"`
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

// Recorded is the script of the session of the real agy that testdata keeps under name.
func Recorded(name string) ([]string, error) {
	data, err := testdata.ReadFile("testdata/" + name + ".jsonl")
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n"), nil
}

func read(script string) (steps []step) {
	for line := range strings.Lines(script) {
		var s step
		if err := json.Unmarshal([]byte(line), &s); err != nil {
			fail("script: %v", err)
		}
		steps = append(steps, s)
	}
	return steps
}

// Run is agy in a process that has FAKE_AGY_RECORD set, the file it keeps the client's lines in, and nothing in any
// other. It follows the steps in the file FAKE_AGY_SCRIPT. With none, it answers each message in its own way: one that
// names a recorded session with that session, "keep working" with a turn that lasts until it is cancelled, "reply first"
// with a reply and then a command, "say nothing" with no reply, "what was said" with the messages its conversation holds,
// and any other with "You said: " and its text. A turn that ends takes 100 tokens in and 10 out. It then also keeps its
// conversations beside the record, so that another process can go on with one or fork it. It does not return.
func Run() {
	if os.Getenv("FAKE_AGY_RECORD") == "" {
		return
	}
	var steps []step
	if script := os.Getenv("FAKE_AGY_SCRIPT"); script != "" {
		data, err := os.ReadFile(script)
		if err != nil {
			fail("%v", err)
		}
		steps = read(string(data))
	}
	f := &fakeAgy{asked: make(chan Msg, 1024), replies: map[string]Msg{}, ids: map[string]json.RawMessage{}, term: make(chan os.Signal, 1), ending: make(chan struct{}), server: Server}
	signal.Notify(f.term, syscall.SIGTERM)
	if !slices.ContainsFunc(steps, func(s step) bool { return s.Dir == "term" }) {
		go func() {
			<-f.term
			linger()
			os.Exit(0)
		}()
	}
	f.replied = sync.NewCond(&f.mu)
	go f.read()
	for _, s := range steps {
		f.play(s)
	}
	if steps == nil {
		f.converse()
	}
	if f.stopped {
		os.Exit(0)
	}
	select {}
}

// converse answers one prompt after another. A prompt that a turn did not wait for runs after it.
func (f *fakeAgy) converse() {
	for {
		m := <-f.asked
		if m.Method() != "session/prompt" {
			continue
		}
		session, text := asks(m)
		f.session.Store(session)
		earlier := held(session)
		var asked []string
		for _, e := range earlier {
			if e.User {
				asked = append(asked, e.Text)
			}
		}
		next := len(earlier) + 1
		f.keep(session, entry{User: true, Text: text})
		say := func(text string) string {
			f.keep(session, entry{Text: text})
			return said(next, text)
		}
		usage := used(100, 10)
		steps, err := Recorded(text)
		switch {
		case err == nil:
		case strings.HasSuffix(text, "keep working"):
			steps = []string{prompted, say("Working"), used(10, 1), `{"dir":"stop","msg":{"id":4}}`}
		case text == "reply first":
			steps = []string{prompted, say("Now the command"), updated(`{"sessionUpdate":"tool_call","toolCallId":"call_1","name":"run_command","status":"completed","kind":"execute","title":"true","rawInput":{"CommandLine":"true"},"rawOutput":{"output":"ok","exit_code":0}}`), usage, answered("end_turn")}
		case text == "say nothing":
			steps = []string{prompted, usage, answered("end_turn")}
		case strings.HasSuffix(text, "what was said"):
			steps = []string{prompted, say(cmp.Or(strings.Join(asked, ", "), "nothing")), usage, answered("end_turn")}
		default:
			steps = []string{prompted, say("You said: " + text), usage, answered("end_turn")}
		}
		play := read(strings.Join(steps, "\n"))
		f.ids[string(play[0].Msg["id"])] = m["id"]
		for _, s := range play[1:] {
			f.play(s)
		}
	}
}

// asks gives the session of a prompt and its text.
func asks(m Msg) (session, text string) {
	var p struct {
		Session string `json:"sessionId"`
		Prompt  []struct{ Text string }
	}
	_ = json.Unmarshal(m["params"], &p)
	for _, part := range p.Prompt {
		text += part.Text
	}
	return p.Session, text
}

const prompted = `{"dir":"out","msg":{"id":4,"method":"session/prompt"}}`

func answered(stop string) string {
	return fmt.Sprintf(`{"dir":"in","msg":{"id":4,"result":{"stopReason":%q}}}`, stop)
}

func updated(update string) string {
	return `{"dir":"in","msg":{"method":"session/update","params":{"update":` + update + `}}}`
}

// used is what agy says after a model call of a prompt that has used input and output tokens.
func used(input, output int) string {
	return updated(fmt.Sprintf(`{"sessionUpdate":"usage_update","used":%d,"size":1048576,"_meta":{"antigravity":{"turnUsage":{"inputTokens":%d,"outputTokens":%d,"totalTokens":%[1]d}}}}`, input+output, input, output))
}

func said(step int, text string) string {
	quoted, _ := json.Marshal(text)
	return updated(fmt.Sprintf(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":%s},"messageId":"step-%d"}`, quoted, step))
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "fake agy: "+format+"\n", args...)
	os.Exit(3)
}

// entry is one step of a conversation of a fake that follows no script, a message of the user's or one of agy's. Its
// number is its place.
type entry struct {
	User bool
	Text string
}

func conversationFile(session string) string {
	return filepath.Join(filepath.Dir(os.Getenv("FAKE_AGY_RECORD")), "agy-"+session+".jsonl")
}

func held(session string) (entries []entry) {
	data, _ := os.ReadFile(conversationFile(session))
	for line := range bytes.Lines(data) {
		var e entry
		_ = json.Unmarshal(line, &e)
		entries = append(entries, e)
	}
	return entries
}

func (f *fakeAgy) keep(session string, entries ...entry) {
	file, err := os.OpenFile(conversationFile(session), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		fail("%v", err)
	}
	defer file.Close()
	for _, e := range entries {
		line, _ := json.Marshal(e)
		file.Write(append(line, '\n'))
	}
}

// fork answers a session/fork as agy does: the copy ends before the first message of the user's after the step. An agy
// before 1.5.28 does not know the key that names the step.
func (f *fakeAgy) fork(m Msg) {
	var p struct {
		Session string `json:"sessionId"`
		Meta    struct {
			JetBrains struct {
				Air struct {
					Fork struct{ MessageID string }
				}
			}
		} `json:"_meta"`
	}
	_ = json.Unmarshal(m["params"], &p)
	entries := held(p.Session)
	if at := p.Meta.JetBrains.Air.Fork.MessageID; at != "" && version() >= "1.5.28" {
		step := -1
		fmt.Sscanf(at, "step-%d", &step)
		if step < 0 || step >= len(entries) {
			f.send(Msg{"id": m["id"], "error": json.RawMessage(fmt.Sprintf(`{"code":-32602,"message":"the session has no step %d to fork at"}`, step))})
			return
		}
		if next := slices.IndexFunc(entries[step+1:], func(e entry) bool { return e.User }); next >= 0 {
			entries = entries[:step+1+next]
		}
	}
	session := uuid()
	f.keep(session, entries...)
	f.opened(m, session)
}

// load answers a session/load, after the conversation's messages.
func (f *fakeAgy) load(m Msg, session string) {
	for n, e := range held(session) {
		kind, id := "agent_message_chunk", fmt.Sprintf(`,"messageId":"step-%d"`, n)
		if e.User {
			kind, id = "user_message_chunk", ""
		}
		text, _ := json.Marshal(e.Text)
		f.send(Msg{"method": json.RawMessage(`"session/update"`), "params": json.RawMessage(fmt.Sprintf(`{"sessionId":%q,"update":{"sessionUpdate":%q,"content":{"type":"text","text":%s}%s}}`, session, kind, text, id))})
	}
	f.opened(m, session)
}

// opened answers a request that opens a session, which starts at agy's own model and effort, a fork's too.
func (f *fakeAgy) opened(m Msg, session string) {
	f.session.Store(session)
	f.model, f.effort = "gemini-4-neon", "high"
	f.send(Msg{"id": m["id"], "result": json.RawMessage(`{"sessionId":"` + session + `",` + f.options() + `}`)})
}

func version() string { return cmp.Or(os.Getenv("FAKE_AGY_VERSION"), "1.6.4") }

type fakeAgy struct {
	// session is the one opened or prompted last, whose id the updates of a script get.
	session atomic.Value
	deaf    atomic.Bool
	out     sync.Mutex
	term    chan os.Signal
	ending  chan struct{}
	stopped bool
	// modes counts the changes of the mode.
	modes int
	// asked are the prompts and cancels, and replies the client's answers by request id.
	asked   chan Msg
	mu      sync.Mutex
	replied *sync.Cond
	replies map[string]Msg
	server  string
	model   string
	effort  string
	// ids are the client's ids of the recorded requests.
	ids map[string]json.RawMessage
}

func (f *fakeAgy) print(line []byte) {
	f.out.Lock()
	defer f.out.Unlock()
	os.Stdout.Write(append(line, '\n'))
}

func (f *fakeAgy) send(m Msg) {
	m["jsonrpc"] = json.RawMessage(`"2.0"`)
	line, _ := json.Marshal(m)
	f.print(line)
}

// play runs one step. It waits for what the client is to write, and any other line in its place is a failure.
func (f *fakeAgy) play(s step) {
	switch s.Dir {
	case "wait":
		time.Sleep(time.Duration(s.Ms) * time.Millisecond)
	case "gate":
		waitForGate()
	case "term":
		<-f.term
		close(f.ending)
		f.stopped = true
	case "deaf":
		f.deaf.Store(true)
	case "hear":
		f.deaf.Store(false)
	case "raw":
		f.print([]byte(s.Text))
	case "join":
		f.join(string(s.Msg["id"]), s.Count)
	case "stop":
		f.stop(string(s.Msg["id"]))
	case "in":
		if s.Msg.Method() == "" {
			s.Msg["id"] = f.ids[string(s.Msg["id"])]
		}
		if s.Msg.Method() == "session/update" {
			var params Msg
			_ = json.Unmarshal(s.Msg["params"], &params)
			if params["sessionId"] == nil {
				params["sessionId"], _ = json.Marshal(f.session.Load())
			}
			s.Msg["params"], _ = json.Marshal(params)
		}
		line, _ := json.Marshal(s.Msg)
		var m Msg
		_ = json.Unmarshal(bytes.ReplaceAll(line, []byte(Server), []byte(f.server)), &m)
		f.send(m)
	case "out":
		if want := s.Msg.Method(); want != "" {
			got := <-f.asked
			if got.Method() != want {
				fail("got %s, want %s", got.Method(), want)
			}
			f.ids[string(s.Msg["id"])] = got["id"]
			return
		}
		id := string(s.Msg["id"])
		f.mu.Lock()
		defer f.mu.Unlock()
		for f.replies[id] == nil {
			f.replied.Wait()
		}
		if got, want := f.replies[id], s.Msg; !sameJSON(got["result"], want["result"]) || !sameJSON(got["error"], want["error"]) {
			fail("answer to %s is %s%s, want %s%s", id, got["result"], got["error"], want["result"], want["error"])
		}
		delete(f.replies, id)
	default:
		fail("no step %q", s.Dir)
	}
}

// join takes count prompts into the turn of the prompt id, as the real agy does: each one answers the one before it, and
// of those that come together the newest goes first. The last one then has the turn's end as its answer.
func (f *fakeAgy) join(id string, count int) {
	for count > 0 {
		together := []Msg{<-f.asked}
		for late := time.After(50 * time.Millisecond); late != nil; {
			select {
			case m := <-f.asked:
				together = append(together, m)
			case <-late:
				late = nil
			}
		}
		for _, m := range slices.Backward(together) {
			if m.Method() != "session/prompt" {
				fail("got %s, want session/prompt", m.Method())
			}
			f.send(Msg{"id": f.ids[id], "result": json.RawMessage(`{"stopReason":"end_turn"}`)})
			f.ids[id] = m["id"]
			count--
		}
	}
}

// stop cancels the prompt id once the client stops the turn. A message that comes before that is cancelled too, and stays
// in the conversation, as in the real agy.
func (f *fakeAgy) stop(id string) {
	open := []json.RawMessage{f.ids[id]}
	for m := <-f.asked; m.Method() != "session/cancel"; m = <-f.asked {
		session, text := asks(m)
		f.keep(session, entry{User: true, Text: text})
		open = append(open, m["id"])
	}
	for _, id := range open {
		f.send(Msg{"id": id, "result": json.RawMessage(`{"stopReason":"cancelled"}`)})
	}
}

// waitForGate waits until the test opens the gate, and closes it again.
func waitForGate() {
	for os.Remove(os.Getenv("FAKE_AGY_GATE")) != nil {
		time.Sleep(time.Millisecond)
	}
}

func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	_ = json.Unmarshal(a, &x)
	_ = json.Unmarshal(b, &y)
	return reflect.DeepEqual(x, y)
}

// read keeps every line of the client's in the record and answers the handshake and the changes of the options.
func (f *fakeAgy) read() {
	record, err := os.OpenFile(os.Getenv("FAKE_AGY_RECORD"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		fail("%v", err)
	}
	in := bufio.NewReader(os.Stdin)
	for {
		for f.deaf.Load() {
			time.Sleep(time.Millisecond)
		}
		line, err := in.ReadBytes('\n')
		if err != nil {
			linger()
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

// linger is how long a fake with FAKE_AGY_LINGER takes to end.
func linger() {
	if d, err := time.ParseDuration(os.Getenv("FAKE_AGY_LINGER")); err == nil {
		time.Sleep(d)
	}
}

func (f *fakeAgy) take(m Msg) {
	method := m.Method()
	if refused := os.Getenv("FAKE_AGY_REFUSES"); refused != "" && strings.HasPrefix(refused, method+" ") {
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
		if os.Getenv("FAKE_AGY_SILENT") != "" {
			return
		}
		if delay, err := time.ParseDuration(os.Getenv("FAKE_AGY_DELAY")); err == nil {
			time.Sleep(delay)
		}
		if os.Getenv("FAKE_AGY_GATED") != "" {
			waitForGate()
		}
		if os.Getenv("FAKE_AGY_LATE") != "" {
			<-f.ending
		}
		f.send(Msg{"id": m["id"], "result": json.RawMessage(`{"protocolVersion":1,"agentInfo":{"name":"Antigravity ACP Server","version":"` + version() + `"}}`)})
	case "session/new", "session/resume", "session/fork", "session/load":
		var p struct {
			Session string                  `json:"sessionId"`
			Servers []struct{ Name string } `json:"mcpServers"`
		}
		_ = json.Unmarshal(m["params"], &p)
		if len(p.Servers) > 0 {
			f.server = p.Servers[0].Name
		}
		scripted := os.Getenv("FAKE_AGY_SCRIPT") != ""
		switch {
		case scripted && (method == "session/fork" || method == "session/load"):
			f.asked <- m
		case method == "session/fork":
			f.fork(m)
		case method == "session/load":
			f.load(m, p.Session)
		case p.Session == "" && !scripted:
			f.opened(m, uuid())
		default:
			f.opened(m, cmp.Or(p.Session, Session))
		}
	case "session/set_config_option":
		var p struct{ ConfigID, Value string }
		_ = json.Unmarshal(m["params"], &p)
		if p.ConfigID == "model" {
			f.model = p.Value
		} else {
			f.effort = p.Value
		}
		f.send(Msg{"id": m["id"], "result": json.RawMessage(`{` + f.options() + `}`)})
	case "session/set_mode":
		f.modes++
		if f.modes > 1 && os.Getenv("FAKE_AGY_MODES") != "" {
			f.asked <- m
			return
		}
		f.send(Msg{"id": m["id"], "result": json.RawMessage(`{}`)})
	default:
		f.asked <- m
	}
}

// options are the session's options. A model takes over the level of the one before.
func (f *fakeAgy) options() string {
	return fmt.Sprintf(`"configOptions":[{"id":"model","currentValue":%q},{"id":"thought_level","currentValue":%q}]`, f.model, f.effort)
}

func uuid() string {
	b := make([]byte, 16)
	rand.Read(b)
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
