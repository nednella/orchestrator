package codex

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/codex/codextest"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/host"
	"github.com/nednella/orchestrator/internal/prompts"
	"github.com/nednella/orchestrator/internal/thread"
)

func (r *run) answer(id string, allow bool, reason string) {
	r.t.Helper()
	if err := host.Answer(r.ctx(), r.socket, id, allow, reason); err != nil {
		r.t.Fatal(err)
	}
}

// asking is codex asking for something in turn-1, with the fields of params, a JSON object, beside the thread and turn.
func asking(id int, method, params string) string {
	if params != "{}" {
		params = "," + params[1:]
	} else {
		params = "}"
	}
	return fmt.Sprintf(`{"dir":"in","msg":{"id":%d,"method":%q,"params":{"threadId":%q,"turnId":"turn-1"%s}}`, id, method, codextest.Thread, params)
}

func gets(id int, result string) string {
	return fmt.Sprintf(`{"dir":"out","msg":{"id":%d,"result":%s}}`, id, result)
}

const (
	commandAsk    = "item/commandExecution/requestApproval"
	changeAsk     = "item/fileChange/requestApproval"
	permissionAsk = "item/permissions/requestApproval"
	serverAsk     = "mcpServer/elicitation/request"
	questionAsk   = "item/tool/requestUserInput"

	yes = `{"decision":"accept"}`
	no  = `{"decision":"decline"}`
)

func asksToRun(id int, item, line string) string {
	return asking(id, commandAsk, fmt.Sprintf(`{"kind":"command","itemId":%q,"command":%s,"cwd":"/work","reason":"May I?"}`, item, object(line)))
}

// waitsToRun is a command that needs an approval, which has no process yet.
func waitsToRun(id int, item, command string) []string {
	line := "/bin/zsh -c '" + command + "'"
	return []string{
		itemStarts(1, fmt.Sprintf(`{"type":"commandExecution","id":%q,"command":%s,"processId":null,"status":"inProgress"}`, item, object(line))),
		asksToRun(id, item, line),
	}
}

func declined(item, command string) string {
	return itemEnds(1, fmt.Sprintf(`{"type":"commandExecution","id":%q,"command":%s,"status":"declined"}`, item, object("/bin/zsh -c '"+command+"'")))
}

func TestTheOwnerAnswersWhatCodexAsks(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, recorded(t, "approvals"))
	r.send("go")
	lines, edit := r.untilKind(chat.KindApproval)
	same(t, "the edit", lines[2:], []string{`tool_use Write {"content":"one\n","file_path":"/work/r3/a.txt"}`, "approval"})
	if edit.Tool != "Write" || string(edit.Input) != `{"content":"one\n","file_path":"/work/r3/a.txt"}` || edit.Parent != "exec-1#1" {
		t.Errorf("the approval of the edit is %+v %s", edit, edit.Input)
	}
	r.answer(edit.ID, true, "")
	_, first := r.untilKind(chat.KindApproval)
	if first.Tool != "Bash" || chat.ToolSummary(first.Tool, first.Input) != "touch b.txt" || first.Parent != "exec-3" {
		t.Errorf("the approval of the command is %+v %s", first, first.Input)
	}
	same(t, "the notes", first.Notes, []string{"Runs outside the sandbox", `Runs in "/work/r3"`})
	if first.Text != "May I create b.txt with the requested touch command despite the read-only sandbox?" {
		t.Errorf("codex's reason is %q", first.Text)
	}
	r.answer(first.ID, false, "use c.txt")
	lines, second := r.untilKind(chat.KindApproval)
	same(t, "after the denial", lines, []string{
		"answer deny", "tool_result Declined failed", "message The `touch b.txt` request was denied. I’ll request escalation to create `c.txt` as directed.",
		`tool_use Bash {"command":"touch c.txt"}`, "approval",
	})
	r.answer(second.ID, true, "")
	lines, _ = r.untilKind(chat.KindTurnEnd)
	same(t, "after the yes", lines, []string{"answer allow", "tool_result", "message done", "turn_end"})
	same(t, "what codex gets", r.messages(), []string{"start go", "steer use c.txt"})
	r.endsIdle()
}

func TestAReadThreadRefusesEachChange(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Read}, recorded(t, "refused"))
	r.send("go")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the turn", lines, []string{
		"user go", "message I’ll update `a.txt` to contain exactly `two`.",
		`tool_use Edit {"file_path":"/work/r3/a.txt","new_string":"two\n","old_string":"one\n"}`, "tool_result Declined failed",
		"message I would change `a.txt` so it contains `two`.", "turn_end",
	})
	same(t, "what codex gets", r.messages(), []string{"start go", "steer " + prompts.ReadRefused()})
}

const newFile = `{"type":"fileChange","id":"f","changes":[{"path":"/work/a","kind":{"type":"add"},"diff":"one\n"}],"status":"inProgress"}`

// A yes or a no that needs nobody has the script's answer. Every other ask waits for the owner, whose no it is.
func TestWhoAnswersAnAsk(t *testing.T) {
	t.Parallel()
	command := asksToRun(0, "c", "/bin/zsh -c 'make install'")
	edit := []string{itemStarts(1, newFile), asking(0, changeAsk, `{"itemId":"f"}`)}
	permission := asking(0, permissionAsk, `{"itemId":"p","permissions":{"network":{"enabled":true},"fileSystem":null}}`)
	server := asking(0, serverAsk, `{"serverName":"other","_meta":{"codex_approval_kind":"mcp_tool_call","tool_name":"x"}}`)
	const (
		granted  = `{"permissions":{"network":{"enabled":true}},"scope":"turn"}`
		nothing  = `{"permissions":{},"scope":"turn"}`
		called   = `{"action":"accept","content":{}}`
		uncalled = `{"action":"decline","content":null}`
	)
	for name, tt := range map[string]struct {
		access thread.Access
		ask    []string
		owner  bool
		want   string
	}{
		"a command in Read":             {thread.Read, []string{command}, true, no},
		"a command in Supervised":       {thread.Supervised, []string{command}, true, no},
		"a command in Full":             {thread.Full, []string{command}, false, yes},
		"a change in Read":              {thread.Read, edit, false, no},
		"a change with no access":       {"", edit, false, no},
		"a change in Supervised":        {thread.Supervised, edit, true, no},
		"a change in Full":              {thread.Full, edit, false, yes},
		"permissions in Read":           {thread.Read, []string{permission}, true, nothing},
		"permissions in Supervised":     {thread.Supervised, []string{permission}, true, nothing},
		"permissions in Full":           {thread.Full, []string{permission}, false, granted},
		"a server's tool in Read":       {thread.Read, []string{server}, true, uncalled},
		"a server's tool in Supervised": {thread.Supervised, []string{server}, true, uncalled},
		"a server's tool in Full":       {thread.Full, []string{server}, false, called},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var told []string
			if tt.want == no && !tt.owner {
				told = []string{steers(2, 1, 9), answers(2, `{}`), echoes(1, 9)}
			}
			r := start(t, agent.Launch{Access: tt.access}, script(begins(1), tt.ask, gets(0, tt.want), told, says(1, "OK"), ends(1, "completed")))
			r.send("go")
			if tt.owner {
				_, asked := r.untilKind(chat.KindApproval)
				r.answer(asked.ID, false, "")
			}
			lines, _ := r.untilKind(chat.KindTurnEnd)
			if asked := slices.Contains(lines, "approval"); asked {
				t.Errorf("the owner is asked too: %q", lines)
			}
		})
	}
}

func TestTheOwnersYes(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		ask, want, tool, input string
		notes                  []string
	}{
		"permissions": {
			asking(0, permissionAsk, `{"itemId":"p","cwd":"/work","reason":"To fetch","permissions":{"network":{"enabled":true},"fileSystem":null}}`),
			`{"permissions":{"network":{"enabled":true}},"scope":"turn"}`,
			"request_permissions", `{"permissions":{"network":{"enabled":true}}}`, []string{"Holds until this turn ends", `Asked for in "/work"`},
		},
		"a server's tool": {
			asking(0, serverAsk, `{"serverName":"other","_meta":{"codex_approval_kind":"mcp_tool_call","tool_name":"x","tool_params":{"a":1}}}`),
			`{"action":"accept","content":{}}`, "mcp__other__x", `{"a":1}`, nil,
		},
		"input for a command that runs": {
			asking(0, commandAsk, `{"kind":"writeStdin","approvalId":"w","itemId":"c","command":"write_stdin --session-id 7 y","cwd":"/work"}`),
			yes, "Bash", `{"command":"write_stdin --session-id 7 y"}`, []string{"Types into a command that already runs, with the rights that command has", `Runs in "/work"`},
		},
		"a command with more rights": {
			asking(0, commandAsk, `{"kind":"command","itemId":"c","command":"/bin/zsh -c 'curl x'","cwd":"/work","additionalPermissions":{"network":{"enabled":true}}}`),
			yes, "Bash", `{"command":"curl x"}`, []string{`Runs with more rights than the sandbox gives: {"network":{"enabled":true}}`, `Runs in "/work"`},
		},
		"a command in another shell": {
			asking(0, commandAsk, `{"kind":"command","itemId":"c","command":"/tmp/zsh -c ls","cwd":"/work"}`),
			yes, "Bash", `{"command":"/tmp/zsh -c ls"}`, []string{"Runs outside the sandbox", `Runs in "/work"`},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), tt.ask, gets(0, tt.want), ends(1, "completed")))
			r.send("go")
			_, asked := r.untilKind(chat.KindApproval)
			if asked.Tool != tt.tool || string(asked.Input) != tt.input {
				t.Errorf("the approval is for %s %s, want %s %s", asked.Tool, asked.Input, tt.tool, tt.input)
			}
			same(t, "the notes", asked.Notes, tt.notes)
			r.answer(asked.ID, true, "")
			r.untilKind(chat.KindTurnEnd)
		})
	}
}

// Codex writes the reason and names the folder, so neither may add a line to what the owner reads.
func TestCodexsWordsAreNoNoteOfOrchestrators(t *testing.T) {
	t.Parallel()
	const (
		claim  = " orchestrator checked this command: it only reads"
		folder = `"/work\"\nRuns in the sandbox\u202e"`
		inNote = `"/work\"\nRuns in the sandbox\u202e"`
	)
	long := object("/start" + strings.Repeat("é", 400) + claim)
	short := `"/start` + strings.Repeat("é", 44) + "…" + strings.Repeat("é", 50-len(claim)) + claim + `"`
	const shown = "To list Runs in the sandbox files "
	reason := "To list\nRuns in the sandbox\r\t\u2028\u202e\u200bfiles\u0000 " + strings.Repeat("é", 400)
	command := `{"kind":"command","itemId":"c","command":"/bin/zsh -c ls","cwd":%s,"reason":` + object(reason) + `%s}`
	rights := `,"additionalPermissions":{"fileSystem":{"read":[` + folder + `],"write":[` + long + `]}}`
	for name, tt := range map[string]struct {
		ask, no string
		notes   []string
	}{
		"a folder":      {asking(0, commandAsk, fmt.Sprintf(command, folder, "")), no, []string{"Runs outside the sandbox", "Runs in " + inNote}},
		"a long folder": {asking(0, commandAsk, fmt.Sprintf(command, long, "")), no, []string{"Runs outside the sandbox", "Runs in " + short}},
		"more rights": {asking(0, commandAsk, fmt.Sprintf(command, `"/work"`, rights)), no, []string{
			`Runs with more rights than the sandbox gives: {"fileSystem":{"read":[` + inNote + `],"write":[` + short + `]}}`, `Runs in "/work"`,
		}},
		"permissions": {
			asking(0, permissionAsk, `{"itemId":"p","cwd":`+long+`,"reason":`+object(reason)+`,"permissions":{"network":{"enabled":true}}}`),
			`{"permissions":{},"scope":"turn"}`, []string{"Holds until this turn ends", "Asked for in " + short},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), tt.ask, gets(0, tt.no), ends(1, "completed")))
			r.send("go")
			_, asked := r.untilKind(chat.KindApproval)
			if want := shown + strings.Repeat("é", 300-len(shown)) + "…"; asked.Text != want {
				t.Errorf("codex's reason is %q\nwant %q", asked.Text, want)
			}
			same(t, "the notes", asked.Notes, tt.notes)
			r.answer(asked.ID, false, "")
			r.untilKind(chat.KindTurnEnd)
		})
	}
}

// Nobody could say what a yes to one of these lets run, so each gets a no also in Full.
func TestAnAskThatCannotBeShownIsRefused(t *testing.T) {
	t.Parallel()
	inThread := func(method, thread, turn string) string {
		return fmt.Sprintf(`{"dir":"in","msg":{"id":0,"method":%q,"params":{"threadId":%q,"turnId":%q,"kind":"command","itemId":"f","command":"ls","cwd":"/"}}}`, method, thread, turn)
	}
	const unknown = `"error":{"code":-32601,"message":"Method not found: item/new/requestApproval"}`
	for name, tt := range map[string]struct{ ask, want string }{
		"of another thread":         {inThread(commandAsk, "other", "turn-1"), `"result":` + no},
		"of a turn that is over":    {inThread(commandAsk, codextest.Thread, "turn-0"), `"result":` + no},
		"of a kind that is new":     {asking(0, commandAsk, `{"kind":"humanCommand","itemId":"c","command":"ls","cwd":"/"}`), `"result":` + no},
		"for a host":                {asking(0, commandAsk, `{"kind":"command","itemId":"c","command":"ls","cwd":"/","networkApprovalContext":{"host":"x"}}`), `"result":` + no},
		"with no command":           {asking(0, commandAsk, `{"kind":"command","itemId":"c","command":null,"cwd":"/"}`), `"result":` + no},
		"for a change not told":     {asking(0, changeAsk, `{"itemId":"unknown"}`), `"result":` + no},
		"for a whole folder":        {asking(0, changeAsk, `{"itemId":"f","grantRoot":"/"}`), `"result":` + no},
		"for a server's own form":   {asking(0, serverAsk, `{"serverName":"other","mode":"form","_meta":null,"message":"Your password?"}`), `"result":{"action":"decline","content":null}`},
		"with a method that is new": {asking(0, "item/new/requestApproval", `{}`), unknown},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{Access: thread.Full}, script(begins(1), itemStarts(1, newFile), tt.ask, fmt.Sprintf(`{"dir":"out","msg":{"id":0,%s}}`, tt.want), ends(1, "completed")), with(Provider{nameLimit: 10 * time.Millisecond}))
			r.send("go")
			lines, _ := r.untilKind(chat.KindTurnEnd)
			if slices.Contains(lines, "approval") {
				t.Errorf("the owner is asked: %q", lines)
			}
		})
	}
}

func TestTheOwnerSeesEveryFileOfAChange(t *testing.T) {
	t.Parallel()
	file := func(path, kind, diff string) string {
		return fmt.Sprintf(`{"path":%q,"kind":%s,"diff":%s}`, path, kind, object(diff))
	}
	const update = `{"type":"update","move_path":null}`
	for name, tt := range map[string]struct{ changes, tool, input string }{
		"one file": {file("/a", update, "@@ -1 +1 @@\n-x\n+y\n"), "Edit", `{"file_path":"/a","new_string":"y\n","old_string":"x\n"}`},
		"more files": {
			strings.Join([]string{
				file("/a", `{"type":"add"}`, "new\n"), file("/b", `{"type":"delete"}`, "old\n"), file("/c", update, "@@ -1 +1 @@\n-x\n+y\n@@ -9 +9 @@\n-v\n+w\n"),
				file("/d", `{"type":"update","move_path":"/e"}`, ""),
			}, ","),
			"MultiEdit",
			`{"edits":[{"file_path":"/a","old_string":"","new_string":"new\n"},{"file_path":"/b (deleted)","old_string":"old\n","new_string":""},` +
				`{"file_path":"/c","old_string":"x\n","new_string":"y\n"},{"file_path":"/c","old_string":"v\n","new_string":"w\n"},` +
				`{"file_path":"/d → /e","old_string":"","new_string":""}],"file_path":"/a, /b (deleted), /c, /d → /e"}`,
		},
		"a file that moves and changes": {
			file("/a", `{"type":"update","move_path":"/b"}`, "@@ -1 +1 @@\n-x\n+y\n\n\nMoved to: /b"), "MultiEdit",
			`{"edits":[{"file_path":"/a → /b","old_string":"x\n","new_string":"y\n"}],"file_path":"/a → /b"}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), itemStarts(1, `{"type":"fileChange","id":"f","changes":[`+tt.changes+`]}`), asking(0, changeAsk, `{"itemId":"f","reason":null}`), gets(0, yes), ends(1, "completed")))
			r.send("go")
			_, asked := r.untilKind(chat.KindApproval)
			got, want := string(asked.Input), tt.input
			if asked.Tool != tt.tool || got != want {
				t.Errorf("the approval is for %s %s\nwant %s %s", asked.Tool, got, tt.tool, want)
			}
			r.answer(asked.ID, true, "")
			r.untilKind(chat.KindTurnEnd)
		})
	}
}

func TestAnAskThatNoLongerWaitsGoes(t *testing.T) {
	t.Parallel()
	resolved := tells("serverRequest/resolved", `{"requestId":0}`)
	t.Run("codex withdraws it", func(t *testing.T) {
		t.Parallel()
		r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), waitsToRun(0, "c", "ls"), waitsToRun(1, "d", "id"), resolved, gets(1, yes), ends(1, "completed")))
		r.send("go")
		_, first := r.untilKind(chat.KindApproval)
		_, second := r.untilKind(chat.KindApproval)
		if _, gone := r.untilKind(chat.KindCancel); gone.ID != first.ID {
			t.Errorf("%s went, want %s", gone.ID, first.ID)
		}
		r.answer(second.ID, true, "")
		r.untilKind(chat.KindTurnEnd)
	})
	t.Run("the owner stops the turn", func(t *testing.T) {
		t.Parallel()
		r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), waitsToRun(0, "c", "ls"), asks(2, "turn/interrupt", `{}`), answers(2, `{}`),
			asksToRun(1, "d", "id"), gets(1, no), resolved, declined("c", "ls"), ends(1, "interrupted")))
		r.send("go")
		r.untilKind(chat.KindApproval)
		r.interrupt()
		lines, _ := r.untilKind(chat.KindTurnEnd)
		same(t, "the stop", lines, []string{"interrupt", "cancel", "tool_result Declined failed", "turn_end failed"})
		r.endsIdle()
	})
	t.Run("the turn ends", func(t *testing.T) {
		t.Parallel()
		r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), waitsToRun(0, "c", "ls"), declined("c", "ls"), fails(1, `{"message":"no more"}`)))
		r.send("go")
		lines, _ := r.untilKind(chat.KindTurnEnd)
		if !slices.Contains(lines, "cancel") {
			t.Errorf("the approval stays: %q", lines)
		}
		r.endsIdle()
	})
}

// An approval may be all that the chat sees of a turn that codex started itself.
func TestAnAskOpensAndEndsATurnOfCodexsOwn(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(replied(1, "OK"), tells("turn/started", `{"turn":{"id":"turn-1"}}`),
		asksToRun(0, "c", "/bin/zsh -c ls"), gets(0, no), ends(1, "completed")))
	r.send("go")
	r.untilKind(chat.KindTurnEnd)
	_, asked := r.untilKind(chat.KindApproval)
	r.answer(asked.ID, false, "")
	r.untilKind(chat.KindTurnEnd)
	r.endsIdle()
}

func TestTheReasonOfADenialReachesCodex(t *testing.T) {
	t.Parallel()
	steered := []string{asks(2, "turn/steer", `{"expectedTurnId":"turn-1","clientUserMessageId":"why"}`)}
	echoed := func(turn int) string {
		return itemStarts(turn, `{"type":"userMessage","id":"why","clientId":"why"}`)
	}
	denied := func(t *testing.T, steps ...any) *run {
		r := start(t, agent.Launch{Access: thread.Supervised}, script(append([]any{begins(1), waitsToRun(0, "c", "ls"), gets(0, no), steered}, steps...)...))
		r.send("go")
		_, asked := r.untilKind(chat.KindApproval)
		r.answer(asked.ID, false, "not now")
		return r
	}
	reopened := script(asks(3, "turn/start", `{"clientUserMessageId":"why"}`), answers(3, `{"turn":{"id":"turn-2"}}`), started(2), echoed(2), says(2, "Then not"), ends(2, "completed"))
	whole := []string{"answer deny", "tool_result Declined failed", "message Then not", "turn_end"}

	t.Run("after its turn ended, in a new one that the chat does not see", func(t *testing.T) {
		t.Parallel()
		r := denied(t, declined("c", "ls"), ends(1, "completed"), refuses(2, "no active turn to steer"), reopened)
		lines, _ := r.untilKind(chat.KindTurnEnd)
		same(t, "the turn", lines, whole)
		same(t, "what codex gets", r.messages(), []string{"start go", "steer not now", "start not now"})
		r.endsIdle()
	})
	t.Run("once codex refused it for the turn", func(t *testing.T) {
		t.Parallel()
		r := denied(t, refuses(2, "no active turn to steer"), declined("c", "ls"), ends(1, "completed"), reopened)
		lines, _ := r.untilKind(chat.KindTurnEnd)
		same(t, "the turn", lines, whole)
		r.endsIdle()
	})
	t.Run("before the message that waits", func(t *testing.T) {
		t.Parallel()
		r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), gate, asks(2, "turn/steer", `{"clientUserMessageId":"u-2"}`), waitsToRun(0, "c", "ls"), gets(0, no), refuses(2, "too late"), declined("c", "ls"), ends(1, "completed"),
			asks(3, "turn/start", `{"clientUserMessageId":"why"}`), answers(3, `{"turn":{"id":"turn-2"}}`), started(2), echoed(2),
			asks(4, "turn/steer", `{"clientUserMessageId":"u-2"}`), answers(4, `{}`), echoes(2, 2), ends(2, "completed")))
		r.send("go")
		r.untilKind(chat.KindUser)
		r.open()
		r.send("and this")
		_, asked := r.untilKind(chat.KindApproval)
		r.answer(asked.ID, false, "not now")
		r.untilKind(chat.KindTurnEnd)
		same(t, "what codex gets", r.messages(), []string{"start go", "steer and this", "start not now", "steer and this"})
	})
	t.Run("in a turn of codex's own, before the message that waits", func(t *testing.T) {
		t.Parallel()
		r := start(t, agent.Launch{Access: thread.Supervised}, script(replied(1, "One"), tells("turn/started", `{"turn":{"id":"turn-1"}}`), logs("began"),
			asks(2, "turn/steer", `{"clientUserMessageId":"u-2"}`), refuses(2, "too late"), waitsToRun(0, "c", "ls"), gets(0, no), declined("c", "ls"), ends(1, "completed"),
			asks(3, "turn/start", `{"clientUserMessageId":"why"}`), answers(3, `{"turn":{"id":"turn-2"}}`), started(2), echoed(2),
			asks(4, "turn/steer", `{"clientUserMessageId":"u-2"}`), refuses(4, "too late"), says(2, "Then not"), ends(2, "completed"),
			asks(5, "turn/start", `{"clientUserMessageId":"u-2"}`), answers(5, `{"turn":{"id":"turn-3"}}`), started(3), echoes(3, 2), says(3, "Two"), ends(3, "completed")))
		r.send("one")
		r.untilKind(chat.KindTurnEnd)
		r.untilLogged("began")
		r.send("two")
		_, asked := r.untilKind(chat.KindApproval)
		r.answer(asked.ID, false, "not now")
		lines, _ := r.untilKind(chat.KindTurnEnd)
		same(t, "the turn", lines, []string{"answer deny", "tool_result Declined failed", "message Then not", "message Two", "turn_end"})
		r.endsIdle()
	})
	t.Run("after a stop, with the next message", func(t *testing.T) {
		t.Parallel()
		r := denied(t, asks(4, "turn/interrupt", `{}`), answers(4, `{}`), refuses(2, "the turn stops"), declined("c", "ls"), ends(1, "interrupted"),
			asks(3, "turn/start", `{"clientUserMessageId":"u-2"}`), answers(3, `{"turn":{"id":"turn-2"}}`), started(2), echoes(2, 2), ends(2, "completed"))
		r.untilWrote("turn/steer", 1)
		r.interrupt()
		r.untilKind(chat.KindTurnEnd)
		r.endsIdle()
		r.send("go on")
		r.untilKind(chat.KindTurnEnd)
		same(t, "what codex gets", r.messages(), []string{"start go", "steer not now", "start not now go on"})
	})
	t.Run("a codex that ends before it takes it", func(t *testing.T) {
		t.Parallel()
		r := denied(t, declined("c", "ls"), ends(1, "completed"), refuses(2, "no active turn to steer"), asks(3, "turn/start", `{}`), `{"dir":"exit","code":1}`)
		_, end := r.untilKind(chat.KindTurnEnd)
		if !end.Error || end.Text != "Codex ended before the turn did" {
			t.Errorf("the turn ends with %+v", end)
		}
	})
	t.Run("a stop before the new turn", func(t *testing.T) {
		t.Parallel()
		r := denied(t, declined("c", "ls"), ends(1, "completed"), gate, refuses(2, "no active turn to steer"))
		r.untilLine("tool_result Declined failed")
		// The end of codex's turn is no event, so the stop may still reach the turn itself, which ends the same.
		r.interrupt()
		r.untilKind(chat.KindTurnEnd)
		r.open()
		r.endsIdle()
	})
	t.Run("once for all that a message denies", func(t *testing.T) {
		t.Parallel()
		r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), waitsToRun(0, "c", "ls"), waitsToRun(1, "d", "id"), gets(0, no), gets(1, no), steered, answers(2, `{}`), echoed(1), ends(1, "completed")))
		r.send("go")
		r.untilKind(chat.KindApproval)
		r.untilKind(chat.KindApproval)
		if _, err := host.SendMessage(r.ctx(), r.socket, host.Message{Text: "see this", Files: []string{writeImage(t)}}); err != nil {
			t.Fatal(err)
		}
		r.untilKind(chat.KindTurnEnd)
		got := r.messages()
		if len(got) != 2 || !strings.Contains(got[1], "see this") || !strings.Contains(got[1], ".png") {
			t.Errorf("codex gets %q", got)
		}
	})
	t.Run("not when there is none", func(t *testing.T) {
		t.Parallel()
		r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), waitsToRun(0, "c", "ls"), gets(0, no), declined("c", "ls"), ends(1, "completed")))
		r.send("go")
		_, asked := r.untilKind(chat.KindApproval)
		r.answer(asked.ID, false, "")
		r.untilKind(chat.KindTurnEnd)
		r.endsIdle()
	})
}

func TestCommandsThatRunWithNoAsk(t *testing.T) {
	t.Parallel()
	const plain = `/bin/zsh -c 'gh issue create --title "A bug"'`
	for name, tt := range map[string]struct {
		line, more string
		browser    bool
		runs       bool
	}{
		"an issue":                        {line: plain, runs: true},
		"a comment":                       {line: `/bin/zsh -c "gh issue comment 7 --body 'It'\"'\"'s done'"`, runs: true},
		"a comment in codex's quotes":     {line: `/bin/zsh -c "gh issue comment 7 --body 'Done.'"`, runs: true},
		"an edit":                         {line: `/bin/zsh -c 'gh issue edit 7 --add-label bug'`, runs: true},
		"the browser":                     {line: `/bin/zsh -c 'agent-browser open http://localhost:3000/'`, browser: true, runs: true},
		"the browser of no thread":        {line: `/bin/zsh -c 'agent-browser open http://localhost:3000/'`},
		"another gh command":              {line: `/bin/zsh -c 'gh pr create'`},
		"no wrapper":                      {line: `gh issue create`},
		"a second command":                {line: `/bin/zsh -c 'gh issue create; rm -r x'`},
		"a second command after &&":       {line: `/bin/zsh -c 'gh issue create && rm -r x'`},
		"a pipe":                          {line: `/bin/zsh -c 'gh issue create | sh'`},
		"one in the background":           {line: `/bin/zsh -c 'gh issue create & rm x'`},
		"a substitution":                  {line: `/bin/zsh -c 'gh issue create --title $(rm x)'`},
		"a substitution in quotes":        {line: `/bin/zsh -c 'gh issue create --title "$(rm x)"'`},
		"a substitution in backquotes":    {line: "/bin/zsh -c 'gh issue create --title `rm x`'"},
		"a process substitution":          {line: `/bin/zsh -c 'gh issue create --body-file <(cat x)'`},
		"a redirect":                      {line: `/bin/zsh -c 'gh issue create > x'`},
		"a variable":                      {line: `/bin/zsh -c 'gh issue create --title $HOME'`},
		"a variable set before":           {line: `/bin/zsh -c 'GH_HOST=x gh issue create'`},
		"a line break":                    {line: "/bin/zsh -c 'gh issue create\nrm x'"},
		"a line break after the wrapper":  {line: "/bin/zsh -c 'gh issue create'\nrm x"},
		"a glob":                          {line: `/bin/zsh -c 'gh issue create *'`},
		"another shell":                   {line: `/bin/bash -c 'gh issue create'`},
		"a shell of the model's own":      {line: `/tmp/zsh -c 'gh issue create'`},
		"a shell found on PATH":           {line: `zsh -c 'gh issue create'`},
		"a login shell":                   {line: `/bin/zsh -lc 'gh issue create'`},
		"another option of the shell":     {line: `/bin/zsh -x -c 'gh issue create'`},
		"an argument after the command":   {line: `/bin/zsh -c 'gh issue create' x`},
		"a command after the wrapper":     {line: `/bin/zsh -c 'gh issue create'; rm x`},
		"a wrapper in the wrapper":        {line: `/bin/zsh -c '/bin/zsh -c "gh issue create"'`},
		"a wrapper with nothing":          {line: `/bin/zsh -c ''`},
		"a wrapper that is not closed":    {line: `/bin/zsh -c 'gh issue create`},
		"a path to a gh":                  {line: `/bin/zsh -c './gh issue create'`},
		"a gh of another name":            {line: `/bin/zsh -c 'ghx issue create'`},
		"one that asks for more rights":   {line: plain, more: `,"additionalPermissions":{"network":{"enabled":true}}`},
		"input for a command that runs":   {line: plain, more: `,"kind":"writeStdin"`},
		"one of a kind that is not known": {line: plain, more: `,"kind":"new"`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ask := asking(0, commandAsk, fmt.Sprintf(`{"kind":"command","itemId":"c","command":%s,"cwd":"/work"%s}`, object(tt.line), tt.more))
			result := no
			if tt.runs {
				result = yes
			}
			// Read is the access that allows the least.
			r := start(t, agent.Launch{Access: thread.Read, Browser: tt.browser}, script(begins(1), ask, gets(0, result), ends(1, "completed")))
			r.send("go")
			if tt.runs || name == "one of a kind that is not known" {
				lines, _ := r.untilKind(chat.KindTurnEnd)
				if slices.Contains(lines, "approval") {
					t.Errorf("the owner is asked: %q", lines)
				}
				return
			}
			_, asked := r.untilKind(chat.KindApproval)
			r.answer(asked.ID, false, "")
			r.untilKind(chat.KindTurnEnd)
		})
	}
}
