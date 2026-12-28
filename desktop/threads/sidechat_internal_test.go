package threads

import (
	"slices"
	"testing"

	"github.com/nednella/orchestrator/internal/agent/agy"
	"github.com/nednella/orchestrator/internal/agent/claude"
	"github.com/nednella/orchestrator/internal/chat"
)

func TestLatestReplyIsTheLastFinishedOne(t *testing.T) {
	user := func(id string) chat.Event { return chat.Event{Kind: chat.KindUser, ID: id} }
	reply := func(uuid string) chat.Event { return chat.Event{Kind: chat.KindMessage, UUID: uuid} }
	end := chat.Event{Kind: chat.KindTurnEnd}
	tests := []struct {
		name      string
		events    []chat.Event
		want      int
		compacted bool
	}{
		{"none", []chat.Event{user("u1")}, -1, false},
		{"a turn that runs", []chat.Event{user("u1"), reply("r1")}, -1, false},
		{"the last block of the last ended turn", []chat.Event{user("u1"), reply("r1a"), reply("r1b"), end, user("u2"), reply("r2")}, 2, false},
		{"a subagent's reply", []chat.Event{user("u1"), reply("r1"), {Kind: chat.KindMessage, UUID: "s1", Agent: "call"}, end}, 1, false},
		{"a rewind takes its message back", []chat.Event{user("u1"), reply("r1"), end, user("u2"), reply("r2"), end, {Kind: chat.KindRewind, ID: "u2"}}, 1, false},
		{"from before a compaction", []chat.Event{user("u1"), reply("r1"), end, {Kind: chat.KindCompact}, user("u2")}, -1, true},
		{"after a compaction", []chat.Event{user("u1"), reply("r1"), end, {Kind: chat.KindCompact}, user("u2"), reply("r2"), end}, 5, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, compacted := latestReply(tt.events); got != tt.want || compacted != tt.compacted {
				t.Errorf("latestReply = %d, %v; want %d, %v", got, compacted, tt.want, tt.compacted)
			}
		})
	}
}

func TestAForksChatHoldsWhatItsConversationDoes(t *testing.T) {
	reply := chat.Event{Kind: chat.KindMessage, UUID: "r1"}
	call := chat.Event{Kind: chat.KindToolUse, ID: "c1"}
	ask := chat.Event{Kind: chat.KindApproval, ID: "a1", Parent: "c1"}
	deny := chat.Event{Kind: chat.KindAnswer, ID: "a1", Text: "deny"}
	result := chat.Event{Kind: chat.KindToolResult, Parent: "c1"}
	user := chat.Event{Kind: chat.KindUser, ID: "u2"}
	next := chat.Event{Kind: chat.KindToolUse, ID: "c2"}
	later := chat.Event{Kind: chat.KindMessage, UUID: "r2"}
	end := chat.Event{Kind: chat.KindTurnEnd}
	for _, tt := range []struct {
		name        string
		after, want []chat.Event
	}{
		{"the turn's end", []chat.Event{call, result, end, user, next}, []chat.Event{call, result}},
		{"the agent's exit", []chat.Event{call, {Kind: chat.KindExit}, user}, []chat.Event{call}},
		{"a message during a tool", []chat.Event{call, user, result, next, {Kind: chat.KindToolResult, Parent: "c2"}, end}, []chat.Event{call, result}},
		{"a denial by a message", []chat.Event{call, ask, deny, user, result, next, end}, []chat.Event{call, ask, deny, result}},
		{"a denial with a reason", []chat.Event{call, ask, deny, result, next, end}, []chat.Event{call, ask, deny, result}},
		{"a denial of a subagent's tool", []chat.Event{{Kind: chat.KindApproval, ID: "a1", Agent: "c0"}, deny, next, end}, []chat.Event{{Kind: chat.KindApproval, ID: "a1", Agent: "c0"}, deny}},
		{"a later reply", []chat.Event{call, result, later, end}, []chat.Event{call, result}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			events := append([]chat.Event{{Kind: chat.KindUser, ID: "u1"}, reply}, tt.after...)
			same := func(a, b chat.Event) bool { return a.Kind == b.Kind && a.ID == b.ID && a.Parent == b.Parent }
			if got := forkedEvents(agy.Provider{}, events, 1); !slices.EqualFunc(got[2:], tt.want, same) {
				t.Errorf("after the reply, for whole turns: %+v, want %+v", got[2:], tt.want)
			}
			if got := forkedEvents(claude.Provider{}, events, 1); len(got) != 2 {
				t.Errorf("after the reply: %+v, want nothing", got[2:])
			}
		})
	}
}
