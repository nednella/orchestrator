package chat

import (
	"reflect"
	"slices"
	"testing"
)

func TestAConversationHoldsTheMessagesTheAgentRead(t *testing.T) {
	var c Conversation
	for _, tt := range []struct {
		e    Event
		want []Prompt
	}{
		{Event{Kind: KindUser, ID: "u1", Text: "framed", Body: "one"}, []Prompt{{"u1", "one", "", 0}}},
		{Event{Kind: KindUser, ID: "u2", Text: "two"}, []Prompt{{"u1", "one", "", 0}, {"u2", "two", "", 1}}},
		{Event{Kind: KindRewind, ID: "u2"}, []Prompt{{"u1", "one", "", 0}}},
		{Event{Kind: KindMessage, UUID: "r1"}, []Prompt{{"u1", "one", "", 0}}},
		{Event{Kind: KindMessage, UUID: "s1", Agent: "task"}, []Prompt{{"u1", "one", "", 0}}},
		{Event{Kind: KindQueued, ID: "u3"}, []Prompt{{"u1", "one", "", 0}}},
		{Event{Kind: KindUser, ID: "u3"}, []Prompt{{"u1", "one", "", 0}, {"u3", "", "r1", 0}}},
		// It only denied a tool, but the agent holds it too.
		{Event{Kind: KindUser, ID: "u4", Parent: "ask-1"}, []Prompt{{"u1", "one", "", 0}, {"u3", "", "r1", 0}}},
		{Event{Kind: KindUser, ID: "u5"}, []Prompt{{"u1", "one", "", 0}, {"u3", "", "r1", 0}, {"u5", "", "r1", 2}}},
		{Event{Kind: KindUser, ID: "u6"}, []Prompt{{"u1", "one", "", 0}, {"u3", "", "r1", 0}, {"u5", "", "r1", 2}, {"u6", "", "r1", 3}}},
		// The agent failed before it read it.
		{Event{Kind: KindUnsent, ID: "u6", Error: true}, []Prompt{{"u1", "one", "", 0}, {"u3", "", "r1", 0}, {"u5", "", "r1", 2}}},
		{Event{Kind: KindRewind, ID: "gone"}, []Prompt{{"u1", "one", "", 0}, {"u3", "", "r1", 0}, {"u5", "", "r1", 2}}},
		{Event{Kind: KindRewind, ID: "u3"}, []Prompt{{"u1", "one", "", 0}}},
		{Event{Kind: KindUser, ID: "u7"}, []Prompt{{"u1", "one", "", 0}, {"u7", "", "r1", 0}}},
	} {
		if c.See(tt.e); !slices.Equal(c.Prompts, tt.want) {
			t.Errorf("after %+v the prompts are %v, want %v", tt.e, c.Prompts, tt.want)
		}
	}
}

func TestAConversationChangesOnlyForItsKinds(t *testing.T) {
	kinds := []Kind{KindStart, KindInit, KindUser, KindDelta, KindMessage, KindToolUse, KindToolResult, KindApproval,
		KindAnswer, KindTurnEnd, KindDraft, KindQueued, KindInterrupt, KindCommands, KindCompact, KindThinking,
		KindThought, KindUnsent, KindMode, KindTaskStart, KindTaskEnd, KindRewind,
		KindExit, KindTasks, KindCancel, KindRateLimit}
	for _, k := range kinds {
		if slices.Contains(ConversationKinds, k) {
			continue
		}
		was := Conversation{Prompts: []Prompt{{ID: "a"}, {ID: "b"}}, reply: "r", unanswered: 1}
		c := was
		if c.See(Event{Kind: k, ID: "b", UUID: "u", Error: true}); !reflect.DeepEqual(c, was) {
			t.Errorf("an event of kind %s changed the conversation to %+v; add it to ConversationKinds", k, c)
		}
	}
}

func TestPersistedSkipsWhatOnlyStreams(t *testing.T) {
	for _, tt := range []struct {
		e    Event
		want bool
	}{
		{Event{Kind: KindDelta, Text: "a"}, false},
		{Event{Kind: KindThinking, Text: "a"}, false},
		{Event{Kind: KindThought}, false},
		{Event{Kind: KindThought, Text: "a"}, true},
		{Event{Kind: KindMessage, Text: "a"}, true},
	} {
		if got := tt.e.Persisted(); got != tt.want {
			t.Errorf("%+v: Persisted() = %v, want %v", tt.e, got, tt.want)
		}
	}
}
