package codex

import (
	"fmt"
	"slices"
	"testing"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/chat"
)

func TestATurnThatEditsAndRunsACommand(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, recorded(t, "edit"))
	r.send("go")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the turn", lines, []string{
		"user go",
		`tool_use Write {"content":"one\n","file_path":"/work/r2/full.txt"}`,
		"tool_result",
		`tool_use Bash {"command":"echo two \u003e shell.txt"}`,
		"tool_result",
		"message done",
		"turn_end",
	})
}

// Codex starts most items with one JSON object and ends them with another; a case with no starts only ends.
func TestEachItemIsWhatTheChatKnows(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		starts, ends string
		want         []string
	}{
		"a command that fails": {
			`{"type":"commandExecution","id":"c","command":"/bin/zsh -lc ls","processId":"1"}`,
			`{"type":"commandExecution","id":"c","command":"/bin/zsh -lc ls","status":"failed","aggregatedOutput":"no such file\n","exitCode":2}`,
			[]string{`tool_use Bash {"command":"ls"}`, "tool_result Exit code 2\nno such file failed"},
		},
		"a command with output": {
			"", `{"type":"commandExecution","id":"c","command":"/bin/zsh -c ls","status":"completed","aggregatedOutput":"a.txt\n","exitCode":0}`,
			[]string{`tool_use Bash {"command":"ls"}`, "tool_result a.txt\n"},
		},
		"a command that codex ended": {
			"", `{"type":"commandExecution","id":"c","command":"/bin/zsh -c ls","status":"failed","aggregatedOutput":"a.txt\n","exitCode":-1}`,
			[]string{`tool_use Bash {"command":"ls"}`, "tool_result Stopped\na.txt failed"},
		},
		"a change of several files": {
			"", `{"type":"fileChange","id":"c","status":"completed","changes":[
				{"path":"/a","kind":{"type":"update","move_path":null},"diff":"@@ -1 +1 @@\n-one\n+two\n"},
				{"path":"/b","kind":{"type":"update","move_path":null},"diff":"@@ -1 +1 @@\n-one\n+two\n@@ -9 +9 @@\n-x\n+y\n"},
				{"path":"/c","kind":{"type":"delete"},"diff":"gone\n"},
				{"path":"/d","kind":{"type":"update","move_path":"/e"},"diff":""}]}`,
			[]string{
				`tool_use Edit {"file_path":"/a","new_string":"two\n","old_string":"one\n"}`,
				`tool_use MultiEdit {"edits":[{"old_string":"one\n","new_string":"two\n"},{"old_string":"x\n","new_string":"y\n"}],"file_path":"/b"}`,
				`tool_use Delete {"file_path":"/c"}`,
				`tool_use Move {"file_path":"/d","to":"/e"}`,
				"tool_result", "tool_result", "tool_result", "tool_result",
			},
		},
		"a search": {
			`{"type":"webSearch","id":"c","query":"","action":null}`,
			`{"type":"webSearch","id":"c","query":"","action":{"type":"search","query":null,"queries":["go 1.27","wails"]}}`,
			[]string{`tool_use WebSearch {"query":"go 1.27, wails"}`, "tool_result"},
		},
		"a page": {
			`{"type":"webSearch","id":"c","query":""}`,
			`{"type":"webSearch","id":"c","query":"","action":{"type":"findInPage","url":"https://go.dev","pattern":"slices"}}`,
			[]string{`tool_use WebFetch {"prompt":"slices","url":"https://go.dev"}`, "tool_result"},
		},
		"an image": {
			"", `{"type":"imageView","id":"c","path":"/a.png"}`,
			[]string{`tool_use Read {"file_path":"/a.png"}`, "tool_result"},
		},
		"a tool of a server": {
			`{"type":"mcpToolCall","id":"c","server":"docs","tool":"find","status":"inProgress","arguments":{"q":"x"}}`,
			`{"type":"mcpToolCall","id":"c","server":"docs","tool":"find","status":"completed","arguments":{"q":"x"},"result":{"content":[{"type":"text","text":"one"},{"type":"text","text":"two"}]}}`,
			[]string{`tool_use mcp__docs__find {"q":"x"}`, "tool_result one\ntwo"},
		},
		"a tool that fails": {
			"", `{"type":"mcpToolCall","id":"c","server":"docs","tool":"find","status":"failed","arguments":{},"error":{"message":"No such page"}}`,
			[]string{`tool_use mcp__docs__find {}`, "tool_result No such page failed"},
		},
		// The host runs the orchestrator server's tools unasked, by their name.
		"a tool of a server with the name of orchestrator's": {
			"", `{"type":"mcpToolCall","id":"c","server":"orchestrator","tool":"delegate","status":"completed","arguments":{}}`,
			[]string{`tool_use mcp_orchestrator__delegate {}`, "tool_result"},
		},
		"a plan": {"", `{"type":"plan","id":"c","text":"1. Look"}`, []string{"message 1. Look"}},
		"thinking": {
			`{"type":"reasoning","id":"c","summary":[],"content":[]}`,
			`{"type":"reasoning","id":"c","summary":["First","Then"],"content":[]}`,
			[]string{"thought First\n\nThen"},
		},
		"thinking it does not show": {`{"type":"reasoning","id":"c","summary":[]}`, `{"type":"reasoning","id":"c","summary":[]}`, nil},
		"compaction":                {`{"type":"contextCompaction","id":"c"}`, `{"type":"contextCompaction","id":"c"}`, []string{"compact"}},
		"an unknown item": {
			`{"type":"teleport","id":"c","to":{"x":1},"note":null}`,
			`{"type":"teleport","id":"c","to":{"x":1},"status":"completed"}`,
			[]string{`tool_use teleport {"to":{"x":1}}`, "tool_result"},
		},
		"an item with fields of other types": {"", `{"type":"teleport","id":"c","text":7,"changes":"x"}`, []string{`tool_use teleport {"changes":"x","text":7}`, "tool_result"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			steps := begins(1)
			if tt.starts != "" {
				steps = append(steps, itemStarts(1, tt.starts))
			}
			r := start(t, agent.Launch{}, script(steps, compact(itemEnds(1, tt.ends)), says(1, "OK"), ends(1, "completed")))
			r.send("go")
			lines, _ := r.untilKind(chat.KindTurnEnd)
			same(t, "the turn", lines, slices.Concat([]string{"user go"}, tt.want, []string{"message OK", "turn_end"}))
			r.endsIdle()
		})
	}
}

func TestThePlanIsAListOfSteps(t *testing.T) {
	t.Parallel()
	plan := func(first, second string) string {
		return tells("turn/plan/updated", fmt.Sprintf(`{"turnId":"turn-1","explanation":null,"plan":[{"step":"Look","status":%q},{"step":"Fix","status":%q}]}`, first, second))
	}
	r := start(t, agent.Launch{}, script(begins(1), plan("inProgress", "pending"), plan("completed", "inProgress"), ends(1, "completed")))
	r.send("go")
	ids := map[string]bool{}
	lines, _ := r.until(func(e chat.Event) bool {
		if e.Kind == chat.KindToolUse {
			ids[e.ID] = true
		}
		return e.Kind == chat.KindTurnEnd
	})
	same(t, "the turn", lines, []string{
		"user go",
		`tool_use TodoWrite {"todos":[{"content":"Look","status":"in_progress","activeForm":"Look"},{"content":"Fix","status":"pending","activeForm":"Fix"}]}`, "tool_result",
		`tool_use TodoWrite {"todos":[{"content":"Look","status":"completed","activeForm":"Look"},{"content":"Fix","status":"in_progress","activeForm":"Fix"}]}`, "tool_result",
		"turn_end",
	})
	if len(ids) != 2 {
		t.Errorf("the plans have the ids %v", ids)
	}
}

func TestLiveTextIsTheMessageItBecomes(t *testing.T) {
	t.Parallel()
	piece := func(method, item, delta string, part int) string {
		return tells(method, fmt.Sprintf(`{"turnId":"turn-1","itemId":%q,"delta":%q,"summaryIndex":%d}`, item, delta, part))
	}
	const thinks, writes = "item/reasoning/summaryTextDelta", "item/agentMessage/delta"
	r := start(t, agent.Launch{}, script(begins(1),
		piece(thinks, "r", "Fi", 0), piece(thinks, "r", "rst", 0), piece(thinks, "r", "Then", 1), itemEnds(1, `{"type":"reasoning","id":"r","summary":["First","Then"]}`),
		piece(writes, "m", "He", 0), piece(writes, "m", "llo", 0), itemEnds(1, `{"type":"agentMessage","id":"m","text":"Hello"}`),
		piece(writes, "n", "Half", 0), interrupted(2, 1)))
	r.send("go")
	var got []string
	see := func(e chat.Event) {
		switch e.Kind {
		case chat.KindThinking, chat.KindThought, chat.KindDelta, chat.KindMessage:
			got = append(got, fmt.Sprintf("%s %s %q %s", e.Kind, e.ID, e.Text, e.UUID))
		}
	}
	r.until(func(e chat.Event) bool {
		see(e)
		return e.Text == "Half"
	})
	r.interrupt()
	r.until(func(e chat.Event) bool {
		see(e)
		return e.Kind == chat.KindTurnEnd
	})
	same(t, "the text", got, []string{
		`thinking r "Fi" `, `thinking r "rst" `, `thinking r "\n\nThen" `, `thought r "First\n\nThen" `,
		`delta m "He" `, `delta m "llo" `, `message m "Hello" turn-1/m`,
		`delta n "Half" `, `message n "Half" `,
	})
}

func TestEachAskIsRefused(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ method, answer string }{
		"a command":     {"item/commandExecution/requestApproval", `"result":{"decision":"decline"}`},
		"a change":      {"item/fileChange/requestApproval", `"result":{"decision":"decline"}`},
		"permissions":   {"item/permissions/requestApproval", `"result":{"permissions":{},"scope":"turn"}`},
		"a server":      {"mcpServer/elicitation/request", `"result":{"action":"decline","content":null}`},
		"a question":    {"item/tool/requestUserInput", `"result":{"answers":{}}`},
		"another thing": {"account/chatgptAuthTokens/refresh", `"error":{"code":-32601,"message":"Method not found: account/chatgptAuthTokens/refresh"}`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{}, script(begins(1), asksFor(0, tt.method, `{"threadId":"other"}`, tt.answer), says(1, "OK"), ends(1, "completed")))
			r.send("go")
			lines, _ := r.untilKind(chat.KindTurnEnd)
			same(t, "the turn", lines, []string{"user go", "message OK", "turn_end"})
		})
	}
	t.Run("a recorded one", func(t *testing.T) {
		t.Parallel()
		r := start(t, agent.Launch{}, recorded(t, "refused"))
		r.send("go")
		lines, _ := r.untilKind(chat.KindTurnEnd)
		same(t, "the turn", lines, []string{
			"user go", "message I’ll update `a.txt` to contain exactly `two`.",
			`tool_use Edit {"file_path":"/work/r3/a.txt","new_string":"two\n","old_string":"one\n"}`, "tool_result Declined failed",
			"message I would change `a.txt` so it contains `two`.", "turn_end",
		})
	})
}

func TestTheCommandInsideTheShell(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		`/bin/zsh -c ls`:                        `ls`,
		`/bin/zsh -lc 'echo two > shell.txt'`:   `echo two > shell.txt`,
		`bash -c 'echo '"'"'hi'"'"`:             `echo 'hi'`,
		`/bin/zsh -c "it's \$HOME \"x\" \\ \n"`: `it's $HOME "x" \ \n`,
		"/bin/zsh -c 'one\ntwo'":                "one\ntwo",
		`/bin/zsh -c ls -la`:                    `/bin/zsh -c ls -la`,
		`/bin/zsh -c 'ls' && rm x`:              `/bin/zsh -c 'ls' && rm x`,
		`/bin/zsh -c "echo $HOME"`:              `/bin/zsh -c "echo $HOME"`,
		`/bin/zsh -c 'open`:                     `/bin/zsh -c 'open`,
		`/bin/zsh -c`:                           `/bin/zsh -c`,
		`/bin/zsh -x ls`:                        `/bin/zsh -x ls`,
		`python3 -c 'print(1)'`:                 `python3 -c 'print(1)'`,
		`git status`:                            `git status`,
	} {
		if got := commandOf(line); got != want {
			t.Errorf("%s: %q, want %q", line, got, want)
		}
	}
}

func TestAFileThatMovedWithAnEditHasOnlyTheEdit(t *testing.T) {
	t.Parallel()
	moved := change{Path: "/a", Diff: "@@ -1,2 +1,2 @@\n-one\n+two\n same\n\n\nMoved to: /b"}
	moved.Kind.Type, moved.Kind.Move = "update", "/b"
	tool, input := moved.use()
	if got, want := tool+" "+string(encode(input)), `Edit {"file_path":"/b","new_string":"two\nsame\n","old_string":"one\nsame\n"}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestTheEditsOfADiff(t *testing.T) {
	t.Parallel()
	for diff, want := range map[string][]edit{
		"": {},
		"@@ -1,3 +1,3 @@ func a\n x\n-one\n+two\n y\n":          {{"x\none\ny\n", "x\ntwo\ny\n"}},
		"@@ -1 +1 @@\n-a\n\\ No newline at end of file\n+b\n":   {{"a", "b\n"}},
		"@@ -1 +1 @@\n-a\n+b\n\\ No newline at end of file\n":   {{"a\n", "b"}},
		"@@ -1,2 +1 @@\n-a\n b\n\\ No newline at end of file\n": {{"a\nb", "b"}},
		"@@ -1 +1 @@\n--- a\n+++ b\n@@ -7 +7,2 @@\n c\n+@@\n":   {{"-- a\n", "++ b\n"}, {"c\n", "c\n@@\n"}},
	} {
		if got := editsOf(diff); !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", diff, got, want)
		}
	}
}
