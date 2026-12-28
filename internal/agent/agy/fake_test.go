package agy

import (
	"bufio"
	"bytes"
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
	"testing"
	"time"
)

const (
	fakeSession = "11111111-1111-4111-8111-111111111111"
	// recordedServer is the orchestrator server's name in testdata, for which the fake writes the one it was given.
	recordedServer = "orchestrator-1a2b3c4d"
)

// step is one line of a fake agy's script. A recorded session of the real agy has steps with dir out, a line the client
// wrote, and in, a line agy wrote. wait waits Ms, gate waits until the test opens it, term waits for SIGTERM, raw writes
// Text as it is, and between deaf and hear the fake does not read its input. join takes Count prompts into the turn of the
// prompt Msg names.
type step struct {
	Dir   string  `json:"dir"`
	Msg   fakeMsg `json:"msg"`
	Ms    int     `json:"ms,omitempty"`
	Text  string  `json:"text,omitempty"`
	Count int     `json:"count,omitempty"`
}

type fakeMsg map[string]json.RawMessage

func (m fakeMsg) method() string {
	var s string
	_ = json.Unmarshal(m["method"], &s)
	return s
}

// TestHelperFakeAgy is not a test: the tests run this binary as agy.
func TestHelperFakeAgy(t *testing.T) {
	script := os.Getenv("FAKE_AGY_SCRIPT")
	if script == "" {
		return
	}
	data, err := os.ReadFile(script)
	if err != nil {
		fail("%v", err)
	}
	var steps []step
	for line := range bytes.Lines(data) {
		var s step
		if err := json.Unmarshal(line, &s); err != nil {
			fail("script: %v", err)
		}
		steps = append(steps, s)
	}
	f := &fakeAgy{asked: make(chan fakeMsg, 1024), replies: map[string]fakeMsg{}, ids: map[string]json.RawMessage{}, term: make(chan os.Signal, 1), ending: make(chan struct{}), server: recordedServer}
	signal.Notify(f.term, syscall.SIGTERM)
	if !slices.ContainsFunc(steps, func(s step) bool { return s.Dir == "term" }) {
		go func() {
			<-f.term
			os.Exit(0)
		}()
	}
	f.replied = sync.NewCond(&f.mu)
	go f.read()
	for _, s := range steps {
		f.play(s)
	}
	if f.stopped {
		os.Exit(0)
	}
	select {}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "fake agy: "+format+"\n", args...)
	os.Exit(3)
}

type fakeAgy struct {
	deaf    atomic.Bool
	out     sync.Mutex
	term    chan os.Signal
	ending  chan struct{}
	stopped bool
	// modes counts the changes of the mode.
	modes int
	// asked are the prompts and cancels, and replies the client's answers by request id.
	asked   chan fakeMsg
	mu      sync.Mutex
	replied *sync.Cond
	replies map[string]fakeMsg
	server  string
	// ids are the client's ids of the recorded requests.
	ids map[string]json.RawMessage
}

func (f *fakeAgy) print(line []byte) {
	f.out.Lock()
	defer f.out.Unlock()
	os.Stdout.Write(append(line, '\n'))
}

func (f *fakeAgy) send(m fakeMsg) {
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
	case "in":
		if s.Msg.method() == "" {
			s.Msg["id"] = f.ids[string(s.Msg["id"])]
		}
		line, _ := json.Marshal(s.Msg)
		var m fakeMsg
		_ = json.Unmarshal(bytes.ReplaceAll(line, []byte(recordedServer), []byte(f.server)), &m)
		f.send(m)
	case "out":
		if want := s.Msg.method(); want != "" {
			got := <-f.asked
			if got.method() != want {
				fail("got %s, want %s", got.method(), want)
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
		together := []fakeMsg{<-f.asked}
		for late := time.After(50 * time.Millisecond); late != nil; {
			select {
			case m := <-f.asked:
				together = append(together, m)
			case <-late:
				late = nil
			}
		}
		for _, m := range slices.Backward(together) {
			if m.method() != "session/prompt" {
				fail("got %s, want session/prompt", m.method())
			}
			f.send(fakeMsg{"id": f.ids[id], "result": json.RawMessage(`{"stopReason":"end_turn"}`)})
			f.ids[id] = m["id"]
			count--
		}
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
			os.Exit(0)
		}
		record.Write(line)
		var m fakeMsg
		if err := json.Unmarshal(line, &m); err != nil {
			fail("the client wrote %s", line)
		}
		f.take(m)
	}
}

func (f *fakeAgy) take(m fakeMsg) {
	method := m.method()
	if refused := os.Getenv("FAKE_AGY_REFUSES"); refused != "" && strings.HasPrefix(refused, method+" ") {
		f.send(fakeMsg{"id": m["id"], "error": json.RawMessage(strings.TrimPrefix(refused, method+" "))})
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
		if os.Getenv("FAKE_AGY_GATED") != "" {
			waitForGate()
		}
		if os.Getenv("FAKE_AGY_LATE") != "" {
			<-f.ending
		}
		version := "1.6.4"
		if v := os.Getenv("FAKE_AGY_VERSION"); v != "" {
			version = v
		}
		f.send(fakeMsg{"id": m["id"], "result": json.RawMessage(`{"protocolVersion":1,"agentInfo":{"name":"Antigravity ACP Server","version":"` + version + `"}}`)})
	case "session/new", "session/resume":
		var p struct {
			Servers []struct{ Name string } `json:"mcpServers"`
		}
		_ = json.Unmarshal(m["params"], &p)
		if len(p.Servers) > 0 {
			f.server = p.Servers[0].Name
		}
		f.send(fakeMsg{"id": m["id"], "result": json.RawMessage(`{"sessionId":"` + fakeSession + `","configOptions":[{"id":"model","currentValue":"gemini-4-neon"},{"id":"thought_level","currentValue":"high"}]}`)})
	case "session/set_config_option", "session/set_mode":
		if method == "session/set_mode" {
			f.modes++
			if f.modes > 1 && os.Getenv("FAKE_AGY_MODES") != "" {
				f.asked <- m
				return
			}
		}
		f.send(fakeMsg{"id": m["id"], "result": json.RawMessage(`{}`)})
	default:
		f.asked <- m
	}
}

// recorded is the script of a session of the real agy, kept in testdata.
func recorded(t *testing.T, name string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

// The steps below are written as agy 1.6.4 writes them, for exchanges that no recorded session holds.

func prompted(id int) string {
	return fmt.Sprintf(`{"dir":"out","msg":{"id":%d,"method":"session/prompt"}}`, id)
}

func answered(id int, stop string) string {
	return fmt.Sprintf(`{"dir":"in","msg":{"id":%d,"result":{"stopReason":%q}}}`, id, stop)
}

func joined(id, count int) string {
	return fmt.Sprintf(`{"dir":"join","msg":{"id":%d},"count":%d}`, id, count)
}

// stopping is agy refusing a prompt because it has not ended a stopped turn yet.
func stopping(id int) string {
	return fmt.Sprintf(`{"dir":"in","msg":{"id":%d,"error":{"code":-32603,"message":"Can't add this prompt to session x: the running prompt is being cancelled; wait for it to finish, then send this prompt again"}}}`, id)
}

func cancelled() string { return `{"dir":"out","msg":{"method":"session/cancel"}}` }

func updated(update string) string {
	return `{"dir":"in","msg":{"method":"session/update","params":{"update":` + update + `}}}`
}

func said(step int, text string) string {
	return updated(fmt.Sprintf(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":%q},"messageId":"step-%d"}`, text, step))
}

func replyEnded() string { return updated(`{"sessionUpdate":"usage_update","used":1,"size":2}`) }

func paused(ms int) string { return fmt.Sprintf(`{"dir":"wait","ms":%d}`, ms) }

const gate = `{"dir":"gate"}`

// scriptedModes makes a change of the mode after the start a step of the script, which modeAsked and modeSet are.
const scriptedModes = "FAKE_AGY_MODES=1"

func modeAsked(id int) string {
	return fmt.Sprintf(`{"dir":"out","msg":{"id":%d,"method":"session/set_mode"}}`, id)
}

func modeSet(id int) string { return fmt.Sprintf(`{"dir":"in","msg":{"id":%d,"result":{}}}`, id) }

// called is a tool call that agy began and that asks nothing.
func called(call string) string {
	return updated(`{"sessionUpdate":"tool_call","status":"in_progress",` + strings.TrimPrefix(call, "{"))
}

// replied is a whole turn of agy's: it takes a prompt, says text and answers.
func replied(id, step int, text string) []string {
	return []string{prompted(id), said(step, text), replyEnded(), answered(id, "end_turn")}
}

// asked is agy asking to make the tool call that call describes, as a JSON object with its toolCallId.
func asked(request int, call string) []string {
	return []string{
		updated(`{"sessionUpdate":"tool_call","status":"pending",` + strings.TrimPrefix(call, "{")),
		fmt.Sprintf(`{"dir":"in","msg":{"id":"%d","method":"session/request_permission","params":{"toolCall":%s,"options":[{"optionId":"allow","kind":"allow_once"},{"optionId":"deny","kind":"reject_once"}]}}}`, request, call),
	}
}

// chose is the client's answer to an ask.
func chose(request int, option string) string {
	return fmt.Sprintf(`{"dir":"out","msg":{"id":"%d","result":{"outcome":{"outcome":"selected","optionId":%q}}}}`, request, option)
}

func ended(call, status string) string {
	return updated(fmt.Sprintf(`{"sessionUpdate":"tool_call_update","toolCallId":%q,"status":%q}`, call, status))
}

func script(parts ...any) []string {
	var steps []string
	for _, p := range parts {
		switch p := p.(type) {
		case string:
			steps = append(steps, p)
		case []string:
			steps = append(steps, p...)
		}
	}
	return steps
}
