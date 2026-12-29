package agy

import (
	"cmp"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/nednella/orchestrator/internal/chat"
)

// askTool is the tool whose approval the chat shows as questions.
const askTool = "AskUserQuestion"

const otherSuffix = "_other"

// form is an elicitation of agy's: a question per field q<n>, whose choices have ids, and a field q<n>_other for an
// answer in the owner's own words.
type form struct{ questions []question }

type question struct {
	field   string
	text    string
	choices []choice
	several bool
	other   bool
}

type choice struct {
	ID    string `json:"const"`
	Title string `json:"title"`
}

func (c *connection) question(id, params json.RawMessage) {
	var p struct {
		Call   string          `json:"toolCallId"`
		Mode   string          `json:"mode"`
		Schema json.RawMessage `json:"requestedSchema"`
	}
	_ = json.Unmarshal(params, &p)
	f, err := readForm(p.Schema)
	if p.Mode != "form" {
		err = errors.New("it is no form")
	}
	if err != nil {
		c.logf("agy's question is declined: %v", err)
		c.rpc.Reply(id, declined)
		return
	}
	call := c.seen(toolCall{ID: cmp.Or(p.Call, "question-"+strings.Trim(string(id), `"`)), Name: questionTool})
	if c.interrupted || call == nil {
		c.rpc.Reply(id, declined)
		return
	}
	c.worked = true
	call.tool, call.input = askTool, f.input()
	c.show(call)
	a := &ask{request: id, call: call, form: f}
	c.asks = append(c.asks, a)
	c.stopTimer()
	c.host.Event(chat.Event{Kind: chat.KindApproval, ID: a.ApprovalID(), Parent: call.id, Tool: call.tool, Input: call.input, Agent: call.agent})
}

// readForm reads the schema of a form. One with a field that is no question, or with two questions of one text, which
// the owner's answers are found by, is an error.
func readForm(schema json.RawMessage) (*form, error) {
	var s struct {
		Properties map[string]struct {
			Type  string   `json:"type"`
			Title string   `json:"title"`
			One   []choice `json:"oneOf"`
			Items struct {
				Any []choice `json:"anyOf"`
			} `json:"items"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(schema, &s); err != nil {
		return nil, err
	}
	f := &form{}
	for field, p := range s.Properties {
		if of, ok := strings.CutSuffix(field, otherSuffix); ok {
			if _, ok := s.Properties[of]; ok && p.Type == "string" {
				continue
			}
		}
		q := question{field: field, text: p.Title, choices: p.One}
		_, q.other = s.Properties[field+otherSuffix]
		switch {
		case p.Type == "array" && len(p.Items.Any) > 0:
			q.choices, q.several = p.Items.Any, true
		case p.Type != "string":
			return nil, errors.New("the field " + field + " is no question")
		}
		if q.text == "" || slices.ContainsFunc(f.questions, func(o question) bool { return o.text == q.text }) {
			return nil, errors.New("the field " + field + " has no text of its own")
		}
		f.questions = append(f.questions, q)
	}
	if len(f.questions) == 0 {
		return nil, errors.New("it asks nothing")
	}
	slices.SortFunc(f.questions, func(a, b question) int {
		return cmp.Or(cmp.Compare(a.number(), b.number()), cmp.Compare(a.field, b.field))
	})
	return f, nil
}

// number is the n of a field q<n>.
func (q question) number() int {
	n, _ := strconv.Atoi(strings.TrimPrefix(q.field, "q"))
	return n
}

// input is the form as the input of an AskUserQuestion call.
func (f *form) input() json.RawMessage {
	type option struct {
		Label       string `json:"label"`
		Description string `json:"description"`
	}
	type asked struct {
		Question string   `json:"question"`
		Header   string   `json:"header"`
		Options  []option `json:"options"`
		Several  bool     `json:"multiSelect"`
	}
	questions := []asked{}
	for _, q := range f.questions {
		a := asked{Question: q.text, Options: []option{}, Several: q.several}
		for _, c := range q.choices {
			a.Options = append(a.Options, option{Label: c.Title})
		}
		questions = append(questions, a)
	}
	return encode(map[string]any{"questions": questions})
}

var declined = map[string]any{"action": "decline"}

func accepted(content map[string]any) map[string]any {
	return map[string]any{"action": "accept", "content": content}
}

// accept is the reply for the owner's answers, which the input holds by the question's text.
func (f *form) accept(input json.RawMessage) map[string]any {
	var given struct {
		Answers map[string]string `json:"answers"`
	}
	_ = json.Unmarshal(input, &given)
	content := map[string]any{}
	for _, q := range f.questions {
		answer := strings.TrimSpace(given.Answers[q.text])
		if answer == "" {
			continue
		}
		picked, words := q.read(answer)
		switch {
		case q.several && len(picked) > 0:
			content[q.field] = picked
		case len(picked) > 0:
			content[q.field] = picked[0]
		}
		if words != "" && q.other {
			content[q.field+otherSuffix] = words
		} else if words != "" && len(q.choices) == 0 {
			content[q.field] = words
		}
	}
	if len(content) == 0 {
		return declined
	}
	return accepted(content)
}

// read splits an answer, the titles the owner picked and then their own words, joined with ", ". A title may hold a
// comma itself, so the longest one that fits is taken.
func (q question) read(answer string) (picked []string, words string) {
	for rest := answer; ; {
		var best choice
		for _, c := range q.choices {
			if (rest == c.Title || strings.HasPrefix(rest, c.Title+", ")) && len(c.Title) > len(best.Title) && !slices.Contains(picked, c.ID) {
				best = c
			}
		}
		if best.Title == "" || !q.several && rest != best.Title {
			return picked, rest
		}
		picked = append(picked, best.ID)
		if rest == best.Title {
			return picked, ""
		}
		rest = rest[len(best.Title)+len(", "):]
	}
}

// decline is the reply when the owner denies the questions, and whether it carries the reason: agy takes one only as
// an answer in the owner's own words.
func (f *form) decline(reason string) (reply map[string]any, told bool) {
	if q := f.questions[0]; reason != "" && q.other {
		return accepted(map[string]any{q.field + otherSuffix: reason}), true
	}
	return declined, false
}
