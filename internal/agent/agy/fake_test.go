package agy

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nednella/orchestrator/internal/agent/agy/agytest"
)

const fakeSession = agytest.Session

// TestHelperFakeAgy is not a test: the tests run this binary as agy.
func TestHelperFakeAgy(t *testing.T) { agytest.Run() }

func recorded(t *testing.T, name string) []string {
	t.Helper()
	steps, err := agytest.Recorded(name)
	if err != nil {
		t.Fatal(err)
	}
	return steps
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
