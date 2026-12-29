package codex

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

const (
	// askTool is the tool whose approval the chat shows as questions.
	askTool = "AskUserQuestion"
	// ownWords comes before an answer that is none of a question's options, as in codex's own terminal.
	ownWords = "user_note: "
)

type question struct {
	ID      string   `json:"id"`
	Text    string   `json:"question"`
	Header  string   `json:"header"`
	Secret  bool     `json:"isSecret"`
	Options []option `json:"options"`
}

type option struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

// readQuestions refuses two questions of one text, which the owner's answers are found by. params are codex's own words:
// an answer repeats some of them, and the owner sees them without the thread's token.
func (c *connection) readQuestions(a *ask, params json.RawMessage) error {
	var p struct {
		Item      string     `json:"itemId"`
		Questions []question `json:"questions"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return err
	}
	if len(p.Questions) == 0 {
		return errors.New("it asks nothing")
	}
	type asked struct {
		Question string   `json:"question"`
		Header   string   `json:"header"`
		Options  []option `json:"options"`
		Several  bool     `json:"multiSelect"`
		Secret   bool     `json:"isSecret,omitempty"`
	}
	var shown []asked
	for _, q := range p.Questions {
		if q.Text == "" || slices.ContainsFunc(shown, func(o asked) bool { return o.Question == q.Text }) {
			return errors.New("the question " + q.ID + " has no text of its own")
		}
		shown = append(shown, asked{Question: q.Text, Header: q.Header, Options: append([]option{}, q.Options...), Secret: q.Secret})
	}
	a.about, a.questions = p.Item, p.Questions
	a.tool, a.input = askTool, c.hidden(encode(map[string]any{"questions": shown}))
	return nil
}

// answersTo is the reply with the owner's answers, which the input holds by the question's text.
func (c *connection) answersTo(questions []question, input json.RawMessage) any {
	var given struct {
		Answers map[string]string `json:"answers"`
	}
	_ = json.Unmarshal(input, &given)
	type answer struct {
		Answers []string `json:"answers"`
	}
	answers := map[string]answer{}
	for _, q := range questions {
		text := strings.TrimSpace(given.Answers[c.start.Hide(q.Text)])
		if text == "" {
			continue
		}
		if i := slices.IndexFunc(q.Options, func(o option) bool { return c.start.Hide(o.Label) == text }); i >= 0 {
			text = q.Options[i].Label
		} else {
			text = ownWords + text
		}
		answers[q.ID] = answer{[]string{text}}
	}
	return map[string]any{"answers": answers}
}
