package orchestration

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/nednella/orchestrator/desktop/evidence"
	"github.com/nednella/orchestrator/desktop/threads"
	chatlog "github.com/nednella/orchestrator/internal/chat"
	ctl "github.com/nednella/orchestrator/internal/control"
)

const (
	viewMessages = "messages"
	viewActivity = "activity"
	viewMedia    = "media"

	readLimit  = 20
	readMost   = 100
	textMost   = 2000  // characters of one entry's text in a page
	answerMost = 40000 // bytes of a whole page
	cutMark    = "… (cut)"
)

// Who an entry is from, besides a thread's id.
const (
	fromOwner = "owner"
	fromApp   = "orchestrator"
	fromAgent = "agent"
	// fromSubagent is any subagent of the thread's agent.
	fromSubagent = "subagent"
)

type readInput struct {
	Thread string `json:"thread"`
	View   string `json:"view"`
	Before int64  `json:"before"`
	Limit  int    `json:"limit"`
}

// entry is one thing a thread's chat holds, at the seq of its first event. From is fromOwner, fromApp, a thread's id,
// fromAgent or fromSubagent; Error marks a tool call that failed.
type entry struct {
	Seq   int64  `json:"seq"`
	At    int64  `json:"at"`
	From  string `json:"from"`
	Text  string `json:"text"`
	Error bool   `json:"error,omitempty"`
}

// page is what read answers for a view: the items, oldest first, and the key to read before for older ones, 0 when
// none is. The key is an entry's seq, or a medium's at.
type page[T any] struct {
	Items  []T   `json:"items"`
	Before int64 `json:"before"`
}

// medium is one item a thread showed the owner, as read gives it: a picture's file, which the Read tool opens, or a
// text card's words. From is agent, or owner for a capture the owner took.
type medium struct {
	ID      string `json:"id"`
	At      int64  `json:"at"`
	Kind    string `json:"kind"`
	From    string `json:"from"`
	Caption string `json:"caption,omitempty"`
	File    string `json:"file,omitempty"`
	Text    string `json:"text,omitempty"`
}

// read answers the read tool: the newest entries of a thread's chat before the seq the input gives, or the media the
// thread showed. Any thread that is not deleted and is no side chat may be read, whatever its
// access or project.
func (c *Commands) read(_ context.Context, _ string, req ctl.Request) (string, error) {
	var in readInput
	if err := decode(req.Opts["input"], &in); err != nil {
		return "", err
	}
	switch {
	case in.Thread == "":
		return "", errors.New("read needs the id of a thread")
	case in.View != "" && in.View != viewMessages && in.View != viewActivity && in.View != viewMedia:
		return "", fmt.Errorf("view is %s, %s or %s, not %q", viewMessages, viewActivity, viewMedia, in.View)
	case in.Limit < 0 || in.Limit > readMost:
		return "", fmt.Errorf("limit is 1 to %d, not %d", readMost, in.Limit)
	}
	if err := c.reachable(in.Thread); err != nil {
		return "", err
	}
	ch, err := c.threads.ChatOf(in.Thread)
	if err != nil {
		return "", err
	}
	var answer any
	if in.View == viewMedia {
		answer = pageOf(c.mediaOf(in.Thread), func(m medium) int64 { return m.At }, in.Before, cmp.Or(in.Limit, readLimit))
	} else {
		events, err := chatlog.ReadLog(ch.Log, 0)
		if err != nil {
			log.Printf("orchestrator: reading the chat log of %s: %v", in.Thread, err)
			return "", fmt.Errorf("Could not read the chat of thread %s", in.Thread)
		}
		all := entries(events, in.View == viewActivity)
		for i := range all {
			all[i].Text = cut(all[i].Text, textMost)
		}
		answer = pageOf(all, func(e entry) int64 { return e.Seq }, in.Before, cmp.Or(in.Limit, readLimit))
	}
	data, err := json.Marshal(answer)
	if err != nil {
		return "", fmt.Errorf("writing the chat of thread %s: %w", in.Thread, err)
	}
	return string(data), nil
}

// entries are the messages of the log in order: each user message, and each reply of the agent with the text blocks
// of one message joined. With activity, each tool call too, which a failed result marks, and what the subagents said and
// did. Their texts are whole.
func entries(events []chatlog.Event, activity bool) []entry {
	var out []entry
	calls := map[string]int{} // a tool call's id to its entry
	joins := ""               // the message id the last entry holds the text of, "" when it is no reply
	for _, e := range events {
		from := fromAgent
		if e.Agent != "" {
			from = fromSubagent
		}
		switch e.Kind {
		case chatlog.KindUser:
			out, joins = append(out, entry{Seq: e.Seq, At: e.At, From: senderOf(e), Text: e.Text}), ""
		case chatlog.KindMessage:
			if from == fromSubagent && !activity {
				continue
			}
			if joins != "" && joins == e.ID {
				out[len(out)-1].Text += "\n\n" + e.Text
				continue
			}
			out, joins = append(out, entry{Seq: e.Seq, At: e.At, From: from, Text: e.Text}), e.ID
		case chatlog.KindToolUse:
			if !activity {
				continue
			}
			text := e.Tool
			if summary := chatlog.ToolSummary(e.Tool, e.Input); summary != "" {
				text += ": " + summary
			}
			calls[e.ID] = len(out)
			out, joins = append(out, entry{Seq: e.Seq, At: e.At, From: from, Text: text}), ""
		case chatlog.KindToolResult:
			if i, ok := calls[e.Parent]; ok && e.Error {
				out[i].Error = true
			}
		}
	}
	return out
}

// mediaOf is what the thread showed the owner, oldest first.
func (c *Commands) mediaOf(id string) []medium {
	out := []medium{}
	for _, e := range c.media.List(id) {
		out = append(out, c.mediumOf(e))
	}
	return out
}

func (c *Commands) mediumOf(e evidence.Evidence) medium {
	m := medium{ID: e.ID, At: e.At, Kind: e.Kind, From: e.Source, Caption: e.Caption, Text: e.Text}
	if e.URL != "" {
		m.File = c.media.File(e.URL)
	}
	return m
}

// senderOf says who sent the user message e: the thread it is from, orchestrator for a text the app wrote, else the owner.
func senderOf(e chatlog.Event) string {
	switch {
	case e.From != "":
		return e.From
	case strings.HasPrefix(e.Text, threads.AppPrompt):
		return fromApp
	}
	return fromOwner
}

// cut keeps text to most characters.
func cut(text string, most int) string {
	runes := []rune(text)
	if len(runes) <= most {
		return text
	}
	return string(runes[:most]) + cutMark
}

// pageOf is the newest limit items before the key before, 0 for the newest of all, kept to answerMost bytes by leaving
// out the oldest. key gives an item's key, which grows from the oldest item to the newest.
func pageOf[T any](all []T, key func(T) int64, before int64, limit int) page[T] {
	end := len(all)
	if before > 0 {
		end = 0
		for end < len(all) && key(all[end]) < before {
			end++
		}
	}
	for start := max(0, end-limit); ; start++ {
		p := page[T]{Items: append([]T{}, all[start:end]...)}
		if start > 0 {
			p.Before = key(all[start])
		}
		if data, _ := json.Marshal(p); len(data) <= answerMost || start >= end-1 {
			return p
		}
	}
}
