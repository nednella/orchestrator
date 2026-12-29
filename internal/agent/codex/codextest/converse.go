package codextest

import (
	"bytes"
	"cmp"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// converse answers one message after another. It does not return.
func (f *fakeCodex) converse() {
	for {
		m := <-f.asked
		if m.Method() != "turn/start" {
			f.send(Msg{"id": m["id"], "error": json.RawMessage(`{"code":-32600,"message":"no active turn"}`)})
			continue
		}
		id, text := message(m)
		earlier := messagesOf(f.thread)
		f.keep(text)
		if lines, err := Recorded(text); err == nil {
			f.replay(m, strings.Join(lines, "\n"))
			continue
		}
		f.turns++
		turn := fmt.Sprintf("said-%d", f.turns)
		f.send(Msg{"id": m["id"], "result": json.RawMessage(fmt.Sprintf(`{"turn":{"id":%q,"status":"inProgress"}}`, turn))})
		f.tell("turn/started", fmt.Sprintf(`"turn":{"id":%q,"status":"inProgress"}`, turn))
		f.tell("item/started", fmt.Sprintf(`"turnId":%q,"item":{"type":"userMessage","id":"user-%[1]s","clientId":%q}`, turn, id))
		reply := "You said: " + text
		switch {
		case strings.HasSuffix(text, "keep working"):
			reply = "Working"
		case strings.HasSuffix(text, "what was said"):
			reply = cmp.Or(strings.Join(earlier, ", "), "nothing")
		case text == "say nothing":
			reply = ""
		}
		if reply != "" {
			quoted, _ := json.Marshal(reply)
			f.tell("item/completed", fmt.Sprintf(`"turnId":%q,"item":{"type":"agentMessage","id":"reply-%[1]s","text":%s}`, turn, quoted))
		}
		f.spent++
		f.tell("thread/tokenUsage/updated", fmt.Sprintf(`"turnId":%q,"tokenUsage":{"total":{"inputTokens":%d,"outputTokens":%d},"last":{"inputTokens":100,"outputTokens":10}}`, turn, 100*f.spent, 10*f.spent))
		status := "completed"
		if reply == "Working" {
			f.untilStopped(turn)
			status = "interrupted"
		}
		f.tell("turn/completed", fmt.Sprintf(`"turn":{"id":%q,"status":%q,"error":null}`, turn, status))
	}
}

// replay plays a recorded turn, which m opens, in the open thread.
func (f *fakeCodex) replay(m Msg, script string) {
	script = strings.NewReplacer(Thread, f.thread, Server, f.server).Replace(script)
	clear(f.messages)
	opened := false
	for _, s := range steps(script) {
		if !opened && s.Dir == "out" {
			opened = true
			f.took(m, s)
			continue
		}
		f.play(s)
	}
}

// untilStopped waits until the client stops the turn. A message that joins the turn before that is forgotten, as by the
// real codex when no step of the turn came after it.
func (f *fakeCodex) untilStopped(turn string) {
	for {
		m := <-f.asked
		switch m.Method() {
		case "turn/interrupt":
			f.send(Msg{"id": m["id"], "result": json.RawMessage(`{}`)})
			return
		case "turn/steer":
			f.send(Msg{"id": m["id"], "result": json.RawMessage(fmt.Sprintf(`{"turnId":%q}`, turn))})
		default:
			fail("got %s in a turn", m.Method())
		}
	}
}

// message gives the client's id of the message that m carries, and its words: what the connection adds goes before them.
func message(m Msg) (id, text string) {
	var p struct {
		ID    string `json:"clientUserMessageId"`
		Input []struct{ Text string }
	}
	_ = json.Unmarshal(m["params"], &p)
	for _, part := range slices.Backward(p.Input) {
		if part.Text != "" {
			return p.ID, part.Text
		}
	}
	return p.ID, ""
}

// tell sends a notification of the open thread's, with fields beside the thread's id.
func (f *fakeCodex) tell(method, fields string) {
	f.send(Msg{"method": json.RawMessage(fmt.Sprintf("%q", method)), "params": json.RawMessage(fmt.Sprintf(`{"threadId":%q,%s}`, f.thread, fields))})
}

func conversationFile(thread string) string {
	return filepath.Join(os.Getenv("CODEX_HOME"), "sessions", thread+".jsonl")
}

// messagesOf are the messages the thread has had, none when there is no such thread.
func messagesOf(thread string) (texts []string) {
	data, _ := os.ReadFile(conversationFile(thread))
	for line := range bytes.Lines(data) {
		var text string
		_ = json.Unmarshal(line, &text)
		texts = append(texts, text)
	}
	return texts
}

func (f *fakeCodex) keep(text string) {
	path := conversationFile(f.thread)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		fail("%v", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		fail("%v", err)
	}
	defer file.Close()
	line, _ := json.Marshal(text)
	file.Write(append(line, '\n'))
}

func newThread() string {
	b := make([]byte, 16)
	rand.Read(b)
	return fmt.Sprintf("%x-%x-7%x-8%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
