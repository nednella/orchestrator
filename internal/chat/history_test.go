package chat

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func fresh(provider string) Event { return Event{Kind: KindStart, Provider: provider, Fresh: true} }

func start(provider string) Event { return Event{Kind: KindStart, Provider: provider} }

func TestAConversationBeganAtTheLatestChangeToItsAgent(t *testing.T) {
	for _, tt := range []struct {
		name     string
		provider string
		events   []Event
		want     int
	}{
		{"no log", "a", nil, 0},
		{"no change", "a", []Event{start("a"), start("a")}, 0},
		{"a change", "b", []Event{start("a"), fresh("b"), start("b")}, 1},
		{"a change that failed", "a", []Event{start("a"), fresh("b"), start("a")}, 0},
		{"a change back", "a", []Event{start("a"), fresh("b"), fresh("a"), start("a")}, 2},
		{"a change back that failed", "b", []Event{start("a"), fresh("b"), fresh("a"), start("b")}, 1},
		{"a change that failed and a later one", "b", []Event{start("a"), fresh("b"), start("a"), fresh("b")}, 3},
	} {
		if got := Began(tt.events, tt.provider); got != tt.want {
			t.Errorf("%s: Began = %d, want %d", tt.name, got, tt.want)
		}
	}
}

func TestAHistoryHoldsWhatWasSaid(t *testing.T) {
	events := []Event{
		start("a"),
		{Kind: KindUser, ID: "u1", Text: "framed", Body: "Look here", Files: []string{"/m/one.png", "/m/two.png"}},
		{Kind: KindMessage, ID: "m1", Text: "I look."},
		{Kind: KindMessage, ID: "m1", Text: "I still look."},
		{Kind: KindToolUse, ID: "t1", Tool: "Bash", Input: json.RawMessage(`{"command":"ls\npwd"}`)},
		{Kind: KindToolUse, ID: "t2", Tool: "Read", Agent: "t0", Input: json.RawMessage(`{"file_path":"/x"}`)},
		{Kind: KindToolUse, ID: "t3", Tool: "Bash", Input: json.RawMessage(`{"command":"` + strings.Repeat("é", 300) + `"}`)},
		{Kind: KindMessage, ID: "m2", Text: "Done."},
		{Kind: KindUser, ID: "u2", Text: "taken back"},
		{Kind: KindMessage, ID: "m3", Text: "taken back too"},
		{Kind: KindRewind, ID: "u2"},
		{Kind: KindUser, ID: "u3", Text: "never read"},
		{Kind: KindUnsent, ID: "u3", Text: "never read", Error: true},
		{Kind: KindUser, ID: "u4", Text: "APPLICATION_PROMPT: hi", Body: "hi", From: "p/aaaaaaaa"},
	}
	text, left := History(events, HistoryMost)
	want := strings.Join([]string{
		"[user]\nLook here\nImages: /m/one.png, /m/two.png",
		"[agent]\nI look.\n\nI still look.",
		"[tool] Bash: ls",
		"[tool] Bash: " + strings.Repeat("é", toolLineMost-7) + "…",
		"[agent]\nDone.",
		"[user, from thread p/aaaaaaaa]\nhi",
	}, "\n\n")
	if text != want || left != 0 {
		t.Errorf("History = %d left,\n%s\nwant\n%s", left, text, want)
	}
	if text, left := History(nil, HistoryMost); text != "" || left != 0 {
		t.Errorf("the History of no chat = %q, %d", text, left)
	}
}

func TestAHistoryHoldsPlansQuestionsAndAnswers(t *testing.T) {
	plan, second := json.RawMessage(`{"plan":"# Plan\n\n1. Add plum\n2. Test it"}`), json.RawMessage(`{"plan":"# Plan two"}`)
	questions := json.RawMessage(`{"questions":[{"question":"Which colour?","options":[{"label":"Red"},{"label":"Blue"}]},{"question":"Which name?"}]}`)
	call := func(id, tool string, input json.RawMessage) []Event {
		return []Event{{Kind: KindToolUse, ID: "t" + id, Tool: tool, Input: input}, {Kind: KindApproval, ID: id, Parent: "t" + id, Tool: tool, Input: input}}
	}
	events := slices.Concat(
		call("1", planTool, plan), []Event{{Kind: KindAnswer, ID: "1", Text: "deny", Body: "Use pears\nnot plums"}},
		call("2", questionTool, questions), []Event{{Kind: KindAnswer, ID: "2", Text: "allow", Input: json.RawMessage(`{"answers":{"Which name?":"Fig, the second","Which colour?":"Blue"}}`)}},
		call("3", planTool, second), []Event{{Kind: KindAnswer, ID: "3", Text: "allow"}},
		call("4", "Bash", json.RawMessage(`{"command":"ls"}`)), []Event{{Kind: KindAnswer, ID: "4", Text: "allow"}},
		call("5", "Bash", json.RawMessage(`{"command":"make"}`)), []Event{{Kind: KindAnswer, ID: "5", Text: "deny"}, {Kind: KindUser, ID: "u", Parent: "5", Text: "Not now"}},
		[]Event{{Kind: KindApproval, ID: "6", Agent: "t0", Tool: "Bash"}, {Kind: KindAnswer, ID: "6", Text: "deny", Body: "a subagent's"}},
	)
	text, _ := History(events, HistoryMost)
	want := strings.Join([]string{
		"[tool] ExitPlanMode\n# Plan\n\n1. Add plum\n2. Test it",
		"[answer] denied ExitPlanMode: # Plan\nUse pears\nnot plums",
		"[tool] AskUserQuestion\nWhich colour?\n- Red\n- Blue\nWhich name?",
		"[answer] AskUserQuestion\nWhich colour?\n> Blue\nWhich name?\n> Fig, the second",
		"[tool] ExitPlanMode\n# Plan two",
		"[answer] approved ExitPlanMode: # Plan two",
		"[tool] Bash: ls",
		"[tool] Bash: make",
		"[answer] denied Bash: make",
		"[user]\nNot now",
	}, "\n\n")
	if text != want {
		t.Errorf("History =\n%s\nwant\n%s", text, want)
	}
}

func TestALongHistoryKeepsItsNewestEntries(t *testing.T) {
	events := []Event{{Kind: KindUser, ID: "u1", Text: "oldest"}, {Kind: KindUser, ID: "u2", Text: strings.Repeat("a", 30)}, {Kind: KindUser, ID: "u3", Text: "newest"}}
	if text, left := History(events, 60); text != "[user]\n"+strings.Repeat("a", 30)+"\n\n[user]\nnewest" || left != 1 {
		t.Errorf("History = %q, %d left", text, left)
	}
	// Each é is two bytes, and none may be cut in half.
	events = append(events, Event{Kind: KindMessage, Text: strings.Repeat("é", 50)})
	if text, left := History(events, 11); text != "[cut] …"+strings.Repeat("é", 5) || left != 3 {
		t.Errorf("History = %q, %d left", text, left)
	}
}

func TestAForksOwnRunsAreNotCopied(t *testing.T) {
	copied := Event{Kind: KindStart, Copied: true}
	for _, tt := range []struct {
		events []Event
		want   int
	}{{nil, -1}, {[]Event{copied}, -1}, {[]Event{copied, {Kind: KindUser}, start("a"), start("a")}, 2}} {
		if got := OwnStart(tt.events); got != tt.want {
			t.Errorf("OwnStart(%v) = %d, want %d", tt.events, got, tt.want)
		}
	}
}
