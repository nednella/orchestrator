package codextest

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// turn is one of a conversation. Runs is set until it ends, and Answers counts what the model answered.
type turn struct {
	ID      string `json:"id"`
	Runs    bool   `json:"runs"`
	Items   []item `json:"items"`
	Answers int    `json:"answers"`
}

// item is a message of the client's, with its id, or without one a reply.
type item struct {
	Client string `json:"client"`
	Text   string `json:"text"`
}

// converse answers one request after another. It does not return.
func (f *fakeCodex) converse() {
	for {
		switch m := <-f.asked; m.Method() {
		case "turn/start":
			f.answer(m)
		case "thread/items/list":
			f.list(m)
		case "thread/revert":
			f.revert(m)
		default:
			f.refuse(m, "no active turn")
		}
	}
}

func (f *fakeCodex) refuse(m Msg, why string) {
	message, _ := json.Marshal(why)
	f.send(Msg{"id": m["id"], "error": json.RawMessage(fmt.Sprintf(`{"code":-32600,"message":%s}`, message))})
}

// answer has the turn that m opens.
func (f *fakeCodex) answer(m Msg) {
	id, text := message(m)
	earlier := f.said()
	if lines, err := Recorded(text); err == nil {
		script := strings.Join(lines, "\n")
		f.begin(recordedTurn(script), id, text)
		f.replay(m, script)
		f.end()
		return
	}
	t := f.begin("said-"+newID(), id, text)
	f.send(Msg{"id": m["id"], "result": json.RawMessage(fmt.Sprintf(`{"turn":{"id":%q,"status":"inProgress"}}`, t.ID))})
	f.tell("turn/started", fmt.Sprintf(`"turn":{"id":%q,"status":"inProgress"}`, t.ID))
	f.echo(t, id)
	status := "completed"
	switch {
	case strings.HasSuffix(text, "keep working"):
		f.reply(t, "Working")
		f.untilStopped(t.ID)
		status = "interrupted"
	case strings.HasSuffix(text, "wait for more"):
		f.reply(t, "Waiting")
		f.reply(t, "You said: "+f.untilJoined(t))
	case strings.HasSuffix(text, "what was said"):
		f.reply(t, cmp.Or(strings.Join(earlier, ", "), "nothing"))
	case text == "say nothing":
		f.reply(t, "")
	default:
		f.reply(t, "You said: "+text)
	}
	f.end()
	f.tell("turn/completed", fmt.Sprintf(`"turn":{"id":%q,"status":%q,"error":null}`, t.ID, status))
}

// begin adds the turn to the conversation, which another process may read while it runs.
func (f *fakeCodex) begin(id, client, text string) *turn {
	f.turns = append(f.turns, turn{ID: id, Runs: true, Items: []item{{client, text}}})
	f.keep()
	return &f.turns[len(f.turns)-1]
}

func (f *fakeCodex) end() {
	f.turns[len(f.turns)-1].Runs = false
	f.keep()
}

// echo tells that the client's message is in the turn.
func (f *fakeCodex) echo(t *turn, client string) {
	f.tell("item/started", fmt.Sprintf(`"turnId":%q,"item":{"type":"userMessage","id":"user-%s","clientId":%q}`, t.ID, client, client))
}

// reply tells what the model answers and what the conversation used up to then. An answer with no text is no item.
func (f *fakeCodex) reply(t *turn, text string) {
	if text != "" {
		quoted, _ := json.Marshal(text)
		f.tell("item/completed", fmt.Sprintf(`"turnId":%q,"item":{"type":"agentMessage","id":"reply-%d","text":%s}`, t.ID, len(t.Items), quoted))
		t.Items = append(t.Items, item{Text: text})
	}
	t.Answers++
	answers := 0
	for _, t := range f.turns {
		answers += t.Answers
	}
	f.tell("thread/tokenUsage/updated", fmt.Sprintf(`"turnId":%q,"tokenUsage":{"total":{"inputTokens":%d,"outputTokens":%d},"last":{"inputTokens":100,"outputTokens":10}}`, t.ID, 100*answers, 10*answers))
}

// recordedTurn is the id of the turn that a recorded script answers its turn/start with.
func recordedTurn(script string) string {
	for _, s := range steps(script) {
		var result struct {
			Turn struct {
				ID string `json:"id"`
			} `json:"turn"`
		}
		if _ = json.Unmarshal(s.Msg["result"], &result); s.Dir == "in" && result.Turn.ID != "" {
			return result.Turn.ID
		}
	}
	return ""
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

// untilJoined waits until a message joins the turn, and gives its text.
func (f *fakeCodex) untilJoined(t *turn) string {
	m := <-f.asked
	if m.Method() != "turn/steer" {
		fail("got %s in a turn that waits for a message", m.Method())
	}
	f.send(Msg{"id": m["id"], "result": json.RawMessage(fmt.Sprintf(`{"turnId":%q}`, t.ID))})
	client, text := message(m)
	t.Items = append(t.Items, item{client, text})
	f.echo(t, client)
	return text
}

// list answers with everything that the conversation holds, the newest first.
func (f *fakeCodex) list(m Msg) {
	data := []json.RawMessage{}
	for _, t := range slices.Backward(f.turns) {
		for _, i := range slices.Backward(t.Items) {
			kind := "agentMessage"
			if i.Client != "" {
				kind = "userMessage"
			}
			text, _ := json.Marshal(i.Text)
			data = append(data, json.RawMessage(fmt.Sprintf(`{"turnId":%q,"item":{"type":%q,"clientId":%q,"content":[{"type":"text","text":%s}]}}`, t.ID, kind, i.Client, text)))
		}
	}
	page, _ := json.Marshal(map[string]any{"data": data, "nextCursor": nil})
	f.send(Msg{"id": m["id"], "result": page})
}

func (f *fakeCodex) revert(m Msg) {
	var before string
	_ = json.Unmarshal(params(m)["beforeTurnId"], &before)
	i := f.indexOf(before)
	if i < 0 {
		f.refuse(m, "turn not found: "+before)
		return
	}
	outcome, keeps := strings.CutPrefix(os.Getenv("FAKE_CODEX_REVERT"), "keep ")
	if !keeps {
		f.turns = f.turns[:i]
		f.keep()
	}
	switch outcome {
	case "":
	case "exit":
		os.Exit(1)
	case "hang":
		fmt.Fprintln(os.Stderr, "codex: the revert hangs")
		return
	default:
		f.send(Msg{"id": m["id"], "error": json.RawMessage(outcome)})
		return
	}
	f.send(Msg{"id": m["id"], "result": json.RawMessage(fmt.Sprintf(`{"thread":{"id":%q}}`, f.thread))})
	f.send(Msg{"method": json.RawMessage(`"thread/reverted"`), "params": json.RawMessage(fmt.Sprintf(`{"threadId":%q}`, f.thread))})
}

func (f *fakeCodex) indexOf(id string) int {
	return slices.IndexFunc(f.turns, func(t turn) bool { return t.ID == id })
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

// said are the client's messages that the conversation holds.
func (f *fakeCodex) said() (texts []string) {
	for _, t := range f.turns {
		for _, i := range t.Items {
			if i.Client != "" {
				texts = append(texts, i.Text)
			}
		}
	}
	return texts
}

func conversationFile(thread string) string {
	return filepath.Join(os.Getenv("CODEX_HOME"), "sessions", thread+".json")
}

// turnsOf is what the thread holds, and whether there is one that has had a message.
func turnsOf(thread string) (turns []turn, held bool) {
	data, err := os.ReadFile(conversationFile(thread))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false
	}
	if err == nil {
		err = json.Unmarshal(data, &turns)
	}
	if err != nil {
		fail("%v", err)
	}
	return turns, true
}

// keep writes the conversation in one step, since another process may read it.
func (f *fakeCodex) keep() {
	path := conversationFile(f.thread)
	data, _ := json.Marshal(f.turns)
	err := os.MkdirAll(filepath.Dir(path), 0o700)
	if err == nil {
		err = os.WriteFile(path+".new", data, 0o600)
	}
	if err == nil {
		err = os.Rename(path+".new", path)
	}
	if err != nil {
		fail("%v", err)
	}
}

func newID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return fmt.Sprintf("%x-%x-7%x-8%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
