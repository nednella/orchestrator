package chat

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"
)

// HistoryMost is how many bytes of its earlier chat a thread's new agent gets.
const HistoryMost = 100 << 10

// toolLineMost is how many characters the line of one tool call has.
const toolLineMost = 200

// Began is the index in a thread's events of the start whose run began the conversation that the agent provider goes on
// with: the latest fresh one of that agent, so that a change to another agent that failed does not count. It is 0 for a
// thread that never changed its agent.
func Began(events []Event, provider string) int {
	for i, e := range slices.Backward(events) {
		if e.Kind == KindStart && e.Fresh && e.Provider == provider {
			return i
		}
	}
	return 0
}

// OwnStart is the index of the first run of the thread's own host, -1 for none: what a fork's log holds before it is its
// source's.
func OwnStart(events []Event) int {
	return slices.IndexFunc(events, func(e Event) bool { return e.Kind == KindStart && !e.Copied })
}

// HistoryKinds are the kinds of event that a History reads.
var HistoryKinds = append([]Kind{KindToolUse, KindApproval, KindAnswer}, ConversationKinds...)

// said is one entry of a History: its text, and the id of the message it is.
type said struct{ id, text string }

// History is the chat of events for an agent that was not there: what the user and the agents said, each plan and
// question whole with the user's answer, and each other tool call in one line, oldest first, without what a rewind took back, what never reached an agent and what subagents did. It keeps
// the newest entries that fit in most bytes, and left is how many older ones it leaves out.
func History(events []Event, most int) (text string, left int) {
	var entries []said
	asked := map[string]Event{} // the approvals by their id
	reply := ""                 // the id of the agent's message the last entry is, whose next block joins it
	message := func(id string) int {
		return slices.IndexFunc(entries, func(s said) bool { return s.id != "" && s.id == id })
	}
	for _, e := range events {
		switch {
		case e.Kind == KindUser:
			entries, reply = append(entries, said{e.ID, userEntry(e)}), ""
		case e.Kind == KindUnsent:
			if at := message(e.ID); e.Error && at >= 0 {
				entries, reply = slices.Delete(entries, at, at+1), ""
			}
		case e.Kind == KindRewind:
			if at := message(e.ID); at >= 0 {
				entries, reply = entries[:at], ""
			}
		case e.Agent != "":
		case e.Kind == KindMessage && reply != "" && reply == e.ID:
			entries[len(entries)-1].text += "\n\n" + e.Text
		case e.Kind == KindMessage:
			entries, reply = append(entries, said{text: "[agent]\n" + e.Text}), e.ID
		case e.Kind == KindToolUse:
			entries, reply = append(entries, said{text: toolEntry(e)}), ""
		case e.Kind == KindApproval:
			asked[e.ID] = e
		case e.Kind == KindAnswer:
			if text := answerEntry(asked[e.ID], e); text != "" {
				entries, reply = append(entries, said{text: text}), ""
			}
		}
	}
	from, size := len(entries), 0
	for from > 0 {
		if size += len(entries[from-1].text) + len("\n\n"); size > most {
			break
		}
		from--
	}
	if from == len(entries) && from > 0 {
		// The newest entry alone is too long: its end is what the chat stopped at.
		from--
		entries[from].text = "[cut] …" + lastBytes(entries[from].text, most)
	}
	texts := make([]string, 0, len(entries)-from)
	for _, s := range entries[from:] {
		texts = append(texts, s.text)
	}
	return strings.Join(texts, "\n\n"), from
}

func userEntry(e Event) string {
	head := "[user]\n"
	if e.From != "" {
		head = "[user, from thread " + e.From + "]\n"
	}
	text := head + cmp.Or(e.Body, e.Text)
	if len(e.Files) > 0 {
		text += "\nImages: " + strings.Join(e.Files, ", ")
	}
	return text
}

func toolEntry(e Event) string {
	var in toolInput
	_ = json.Unmarshal(e.Input, &in)
	switch {
	case e.Tool == planTool && in.Plan != "":
		return "[tool] " + e.Tool + "\n" + in.Plan
	case e.Tool == questionTool && len(in.Questions) > 0:
		text := "[tool] " + e.Tool
		for _, q := range in.Questions {
			text += "\n" + q.Question
			for _, o := range q.Options {
				text += "\n- " + o.Label
			}
		}
		return text
	}
	return "[tool] " + toolLine(e)
}

// answerEntry is the user's answer to the approval asked, "" for a tool call they only let run.
func answerEntry(asked, answer Event) string {
	switch {
	case asked.Tool == "":
		return ""
	case answer.Text == "deny":
		text := "[answer] denied " + toolLine(asked)
		if answer.Body != "" {
			text += "\n" + answer.Body
		}
		return text
	case asked.Tool == planTool:
		return "[answer] approved " + toolLine(asked)
	case asked.Tool == questionTool:
		var in toolInput
		var given struct {
			Answers map[string]string `json:"answers"`
		}
		_ = json.Unmarshal(asked.Input, &in)
		_ = json.Unmarshal(answer.Input, &given)
		text := "[answer] " + asked.Tool
		for _, q := range in.Questions {
			text += "\n" + q.Question + "\n> " + given.Answers[q.Question]
		}
		return text
	}
	return ""
}

func toolLine(e Event) string {
	line := e.Tool
	if summary := ToolSummary(e.Tool, e.Input); summary != "" {
		line += ": " + summary
	}
	if r := []rune(line); len(r) > toolLineMost {
		return string(r[:toolLineMost-1]) + "…"
	}
	return line
}

// lastBytes is the end of s that fits in most bytes, from the start of a character.
func lastBytes(s string, most int) string {
	from := max(0, len(s)-most)
	for from < len(s) && !utf8.RuneStart(s[from]) {
		from++
	}
	return s[from:]
}
