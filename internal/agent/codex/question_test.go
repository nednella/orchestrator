package codex

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/host"
	"github.com/nednella/orchestrator/internal/thread"
)

const twoQuestions = `{"itemId":"q","questions":[` +
	`{"id":"colour","header":"Colour","question":"Which colour?","isOther":true,"isSecret":false,"options":[{"label":"Red, dark","description":"warm"},{"label":"Blue","description":"cold"}]},` +
	`{"id":"name","header":"Name","question":"Which name?","isOther":true,"isSecret":false,"options":null}],"isBlocking":false,"autoResolutionMs":null}`

func (r *run) answerWith(id, input string) {
	r.t.Helper()
	if err := host.AnswerWith(r.ctx(), r.socket, id, json.RawMessage(input)); err != nil {
		r.t.Fatal(err)
	}
}

func TestTheOwnerAnswersCodexsQuestions(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ answers, want string }{
		"an option and own words": {`{"Which colour?":"Red, dark","Which name?":" Fig "}`, `{"answers":{"colour":{"answers":["Red, dark"]},"name":{"answers":["user_note: Fig"]}}}`},
		"own words for an option": {`{"Which colour?":"Green","Which name?":"Fig"}`, `{"answers":{"colour":{"answers":["user_note: Green"]},"name":{"answers":["user_note: Fig"]}}}`},
		"one left out":            {`{"Which colour?":"Blue","Which name?":""}`, `{"answers":{"colour":{"answers":["Blue"]}}}`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// Full allows what codex may do, and answers no question.
			r := start(t, agent.Launch{Access: thread.Full}, script(begins(1), asking(0, questionAsk, twoQuestions), gets(0, tt.want), says(1, "OK"), ends(1, "completed")))
			r.send("go")
			lines, asked := r.untilKind(chat.KindApproval)
			input := `{"questions":[{"question":"Which colour?","header":"Colour","options":[{"label":"Red, dark","description":"warm"},{"label":"Blue","description":"cold"}],"multiSelect":false},` +
				`{"question":"Which name?","header":"Name","options":[],"multiSelect":false}]}`
			same(t, "the question", lines, []string{"user go", "tool_use AskUserQuestion " + input, "approval"})
			if asked.Tool != "AskUserQuestion" || string(asked.Input) != input || asked.Parent != "q" {
				t.Errorf("the approval is %+v %s", asked, asked.Input)
			}
			r.answerWith(asked.ID, `{"answers":`+tt.answers+`}`)
			lines, _ = r.untilKind(chat.KindTurnEnd)
			same(t, "after the answer", lines, []string{"answer allow", "tool_result Answered", "message OK", "turn_end"})
			r.endsIdle()
		})
	}
}

func TestAnAnswerKeepsCodexsWords(t *testing.T) {
	t.Parallel()
	launch, _ := withServer(t, agent.Launch{Access: thread.Supervised})
	ask := asking(0, questionAsk, `{"itemId":"q","questions":[`+
		`{"id":"`+secret+`","question":"Is it `+secret+`?","options":[{"label":"No","description":""},{"label":"Yes, `+secret+`","description":"`+secret+`"}]}]}`)
	r := start(t, launch, script(begins(1), ask, gets(0, `{"answers":{"`+secret+`":{"answers":["Yes, `+secret+`"]}}}`), ends(1, "completed")))
	r.send("go")
	_, asked := r.untilKind(chat.KindApproval)
	input := `{"questions":[{"question":"Is it …?","header":"","options":[{"label":"No","description":""},{"label":"Yes, …","description":"…"}],"multiSelect":false}]}`
	if string(asked.Input) != input {
		t.Errorf("the approval is for %s", asked.Input)
	}
	r.answerWith(asked.ID, `{"answers":{"Is it …?":"Yes, …"}}`)
	r.untilKind(chat.KindTurnEnd)
	r.hides()
}

func TestTheOwnerRefusesCodexsQuestions(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(
		begins(1), asking(0, questionAsk, twoQuestions), gets(0, `{"answers":{}}`), steers(2, 1, 9), answers(2, `{}`), echoes(1, 9), says(1, "OK"), ends(1, "completed")))
	r.send("go")
	_, asked := r.untilKind(chat.KindApproval)
	r.answer(asked.ID, false, "you pick")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "after the no", lines, []string{"answer deny", "tool_result Not answered failed", "message OK", "turn_end"})
	same(t, "what codex gets", r.messages(), []string{"start go", "steer you pick"})
}

func TestAStopEndsCodexsQuestions(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), asking(0, questionAsk, twoQuestions), interrupted(2, 1)))
	r.send("go")
	r.untilKind(chat.KindApproval)
	r.interrupt()
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the stop", lines, []string{"interrupt", "cancel", "tool_result Stopped failed", "turn_end failed"})
	r.endsIdle()
}

func TestQuestionsThatCannotBeAnsweredAreRefused(t *testing.T) {
	t.Parallel()
	for name, params := range map[string]string{
		"none":        `{"itemId":"q","questions":[]}`,
		"no text":     `{"itemId":"q","questions":[{"id":"a","question":""}]}`,
		"text of two": `{"itemId":"q","questions":[{"id":"a","question":"Which?"},{"id":"b","question":"Which?"}]}`,
		"other shape": `{"itemId":"q","questions":"Which?"}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{Access: thread.Full}, script(begins(1), asking(0, questionAsk, params), gets(0, `{"answers":{}}`), says(1, "OK"), ends(1, "completed")))
			r.send("go")
			lines, _ := r.untilKind(chat.KindTurnEnd)
			same(t, "the turn", lines, []string{"user go", "message OK", "turn_end"})
		})
	}
}

func TestASecretAnswerReachesCodexAlone(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(
		begins(1), asking(0, questionAsk, `{"itemId":"q","questions":[{"id":"a","question":"Which key?","isSecret":true}]}`),
		gets(0, `{"answers":{"a":{"answers":["user_note: hunter2"]}}}`), says(1, "OK"), ends(1, "completed")))
	r.send("go")
	_, asked := r.untilKind(chat.KindApproval)
	r.answerWith(asked.ID, `{"answers":{"Which key?":"hunter2"}}`)
	r.untilKind(chat.KindTurnEnd)
	log, err := os.ReadFile(r.log)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(log), "hunter2") || strings.Contains(r.echo.String(), "hunter2") || !strings.Contains(string(log), `"isSecret":true`) {
		t.Errorf("the chat log is\n%s\nand the pane\n%s", log, r.echo)
	}
}
