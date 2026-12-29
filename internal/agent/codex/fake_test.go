package codex

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/nednella/orchestrator/internal/agent/codex/codextest"
)

// TestHelperFakeCodex is not a test: the tests run this binary as codex.
func TestHelperFakeCodex(t *testing.T) { codextest.Run() }

func recorded(t *testing.T, name string) []string {
	t.Helper()
	steps, err := codextest.Recorded(name)
	if err != nil {
		t.Fatal(err)
	}
	return steps
}

// The steps below are written as codex 0.180.0 writes them, for exchanges that no recorded turn holds. The numbers are the
// script's ids of requests.

const gate = `{"dir":"gate"}`

func object(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(data)
}

func asks(id int, method, params string) string {
	return fmt.Sprintf(`{"dir":"out","msg":{"id":%d,"method":%q,"params":%s}}`, id, method, params)
}

func answers(id int, result string) string {
	return fmt.Sprintf(`{"dir":"in","msg":{"id":%d,"result":%s}}`, id, result)
}

func refuses(id int, message string) string {
	return fmt.Sprintf(`{"dir":"in","msg":{"id":%d,"error":{"code":-32600,"message":%s}}}`, id, object(message))
}

// tells is a notification of the thread's, with the fields of params, a JSON object, beside the thread.
func tells(method, params string) string {
	return fmt.Sprintf(`{"dir":"in","msg":{"method":%q,"params":{"threadId":%q,%s}}`, method, codextest.Thread, params[1:])
}

// asksFor is codex asking the client something, and answer what it must get.
func asksFor(id int, method, params, answer string) []string {
	return []string{
		fmt.Sprintf(`{"dir":"in","msg":{"id":%d,"method":%q,"params":%s}}`, id, method, params),
		fmt.Sprintf(`{"dir":"out","msg":{"id":%d,%s}}`, id, answer),
	}
}

// begins is the client opening the turn with the message u-<n>, which codex names turn-<n>.
func begins(n int) []string {
	return []string{
		asks(n, "turn/start", fmt.Sprintf(`{"clientUserMessageId":"u-%d"}`, n)),
		answers(n, fmt.Sprintf(`{"turn":{"id":"turn-%d","status":"inProgress"}}`, n)),
		started(n),
		echoes(n, n),
	}
}

func started(turn int) string {
	return tells("turn/started", fmt.Sprintf(`{"turn":{"id":"turn-%d","status":"inProgress"}}`, turn))
}

// echoes is codex putting the message u-<n> into the turn.
func echoes(turn, n int) string {
	return itemStarts(turn, fmt.Sprintf(`{"type":"userMessage","id":"item-%d","clientId":"u-%[1]d"}`, n))
}

func itemStarts(turn int, item string) string {
	return tells("item/started", fmt.Sprintf(`{"turnId":"turn-%d","item":%s}`, turn, item))
}

func itemEnds(turn int, item string) string {
	return tells("item/completed", fmt.Sprintf(`{"turnId":"turn-%d","item":%s}`, turn, item))
}

func says(turn int, text string) string {
	return itemEnds(turn, fmt.Sprintf(`{"type":"agentMessage","id":"msg-%s","text":%s}`, text, object(text)))
}

func ends(turn int, status string) string {
	return tells("turn/completed", fmt.Sprintf(`{"turn":{"id":"turn-%d","status":%q,"error":null}}`, turn, status))
}

func fails(turn int, reason string) string {
	return tells("turn/completed", fmt.Sprintf(`{"turn":{"id":"turn-%d","status":"failed","error":%s}}`, turn, reason))
}

func runs(turn int, id, command string) string {
	return itemStarts(turn, fmt.Sprintf(`{"type":"commandExecution","id":%q,"command":%s,"processId":%q,"status":"inProgress"}`, id, object("/bin/zsh -c '"+command+"'"), "p-"+id))
}

func ran(turn int, id, command string, exit int) string {
	return itemEnds(turn, fmt.Sprintf(`{"type":"commandExecution","id":%q,"command":%s,"processId":%q,"status":"completed","exitCode":%d}`, id, object("/bin/zsh -c '"+command+"'"), "p-"+id, exit))
}

// interrupted is the client stopping the turn.
func interrupted(id, turn int) []string {
	return []string{asks(id, "turn/interrupt", fmt.Sprintf(`{"turnId":"turn-%d"}`, turn)), answers(id, `{}`), ends(turn, "interrupted")}
}

// logs is codex writing what only the pane shows.
func logs(text string) string {
	return tells("error", fmt.Sprintf(`{"turnId":"none","willRetry":true,"error":{"message":%s}}`, object(text)))
}

func steers(id, turn, n int) string {
	return asks(id, "turn/steer", fmt.Sprintf(`{"expectedTurnId":"turn-%d","clientUserMessageId":"u-%d"}`, turn, n))
}

func terminates(id int, process string) string {
	return asks(id, "thread/backgroundTerminals/terminate", fmt.Sprintf(`{"processId":%q}`, process))
}

// lists is the client asking which commands run.
func lists(id int) string { return asks(id, "thread/backgroundTerminals/list", `{}`) }

// replied is a whole turn that the message u-<n> opens and codex answers with text.
func replied(n int, text string) []string {
	return script(begins(n), says(n, text), ends(n, "completed"))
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

// compact is step on one line, as the script holds it.
func compact(step string) string {
	var line bytes.Buffer
	if err := json.Compact(&line, []byte(step)); err != nil {
		panic(err)
	}
	return line.String()
}
