package codex

import (
	"encoding/json"
	"fmt"
	"maps"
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
	"github.com/nednella/orchestrator/internal/usage"
)

const (
	firstThread  = "33333333-3333-7333-8333-333333333333"
	secondThread = "44444444-4444-7444-8444-444444444444"
)

// of gives the steps to the subagent with the thread, whose turns have ids of their own.
func of(thread string, steps ...any) []string {
	all := script(steps...)
	for i := range all {
		all[i] = strings.NewReplacer(codextest.Thread, thread, `"turn-`, `"`+thread[:4]+`-turn-`).Replace(all[i])
	}
	return all
}

// acts is what the thread's own agent does in turn-1 to the subagent called name.
func acts(call, kind, thread, name string) []string {
	item := fmt.Sprintf(`{"type":"subAgentActivity","id":%q,"kind":%q,"agentThreadId":%q,"agentPath":"/root/%s","model":"gpt-6-luna"}`, call, kind, thread, name)
	return []string{itemStarts(1, item), itemEnds(1, item)}
}

// spawns is the start of the subagent and of its turn.
func spawns(call, thread, name string) []string {
	return script(acts(call, "started", thread, name), of(thread, started(1)))
}

func injects(id int, thread, name, reason string) string {
	return asks(id, "thread/inject_items", fmt.Sprintf(`{"threadId":%q,"items":[{"type":"agent_message","author":"/root","recipient":"/root/%s","content":[{"type":"input_text","text":%s}]}]}`, thread, name, object(reason)))
}

// stops is the client ending the turn of the thread of a subagent.
func stops(id int, thread string) string {
	return asks(id, "turn/interrupt", fmt.Sprintf(`{"threadId":%q,"turnId":"%s-turn-1"}`, thread, thread[:4]))
}

// finds is the client asking for the commands of the thread, and codex naming those that run.
func finds(id int, thread string, commands ...string) []string {
	running := []map[string]string{}
	for _, command := range commands {
		running = append(running, map[string]string{"itemId": "x", "processId": "p-" + command, "command": "/bin/zsh -c '" + command + "'"})
	}
	return []string{asks(id, "thread/backgroundTerminals/list", fmt.Sprintf(`{"threadId":%q}`, thread)), answers(id, object(map[string]any{"data": running}))}
}

func kills(id int, thread, command string) string {
	return asks(id, "thread/backgroundTerminals/terminate", fmt.Sprintf(`{"threadId":%q,"processId":"p-%s"}`, thread, command))
}

const killed = `{"terminated":true}`

// unnamed is a command that needed an approval, whose process codex does not name.
func unnamed(id, command string) string {
	return itemStarts(1, fmt.Sprintf(`{"type":"commandExecution","id":%q,"command":"/bin/zsh -c '%s'","processId":null}`, id, command))
}

func spawned(call, name string) []string {
	return []string{`tool_use Agent {"description":"` + name + `","model":"codex/gpt-6-luna"}`, "task_start local_agent " + name, "tool_result"}
}

func TestTwoSubagentsThatOutliveTheirTurn(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Full}, recorded(t, "subagents"))
	r.send("go")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the turn", lines, script("user go", spawned("call-1", "first"), spawned("call-2", "second"),
		`call-1> tool_use Bash {"command":"sleep 12; echo first"}`, "message SPAWNED", "turn_end"))
	lines, end := r.untilKind(chat.KindTurnEnd)
	same(t, "the subagents", lines, []string{
		`call-2> tool_use Bash {"command":"sleep 6; echo second"}`, "call-2> tool_result second\n", "call-2> message SECOND", "task_end SECOND",
		"call-1> tool_result first\n", "call-1> message FIRST", "task_end FIRST", "turn_end",
	})
	if !end.Quiet {
		t.Error("the end of the work is a turn's")
	}
	r.endsIdle()
}

// Read and Supervised have the same sandbox, and the owner's answer makes the difference: free.txt needed one.
func TestASubagentOfAnEarlierRunGoesOn(t *testing.T) {
	t.Parallel()
	launch, server := withServer(t, agent.Launch{Access: thread.Supervised, Resume: codextest.Thread})
	r := start(t, launch, strings.Split(strings.ReplaceAll(strings.Join(recorded(t, "woken"), "\n"), codextest.Server, server), "\n"))
	r.send("go")
	lines, asked := r.untilKind(chat.KindApproval)
	call := asked.Agent
	same(t, "up to the first ask", lines, []string{
		"user go", `tool_use message_agent {"to":"second"}`, `tool_use Agent {"description":"second"}`, "tool_result", "tool_result", "task_end", "task_start local_agent second", "tool_use wait_agent {}",
		call + `> tool_use Bash {"command":"touch free.txt"}`, call + "> tool_result Exit code 1\nCommand denied by sandbox failed", call + "> tool_use mcp__orchestrator__quick {}", call + "> approval",
	})
	r.answer(asked.ID, true, "")
	_, made := r.untilKind(chat.KindApproval)
	if made.Parent != "exec-2" || made.Tool != "Bash" || string(made.Input) != `{"command":"touch made.txt"}` || call == "" {
		t.Errorf("the approval is %+v %s", made, made.Input)
	}
	r.answer(made.ID, true, "")
	_, denied := r.untilKind(chat.KindApproval)
	r.answer(denied.ID, false, "")
	lines, _ = r.untilKind(chat.KindTurnEnd)
	const reply = "Step 1 failed; step 2 worked; step 3 worked; step 4 was refused."
	same(t, "the end", lines, []string{"answer deny", call + "> tool_result Declined failed", call + "> message " + reply, "task_end " + reply, "tool_result", "message " + reply, "turn_end"})
	r.endsIdle()
}

func TestTheReasonOfADenialReachesTheSubagent(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, recorded(t, "told"))
	r.send("go")
	_, asked := r.untilKind(chat.KindApproval)
	if asked.Agent != "call-1" || asked.Text != "May I create the requested reason.txt file in the repository?" {
		t.Errorf("the approval is %+v", asked)
	}
	r.send("Reply with the one word ORANGE.")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	if at := slices.Index(lines, "call-1> message ORANGE"); at < 0 || lines[at+1] != "task_end ORANGE" {
		t.Errorf("after the denial:\n%s", strings.Join(lines, "\n"))
	}
	same(t, "what the thread's own agent gets", r.messages(), []string{"start go"})
	r.endsIdle()
}

func TestEachSubagentGetsItsEnd(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		steps []string
		want  []string
	}{
		"it ends":           {of(firstThread, says(1, "Done"), ends(1, "completed")), []string{"call-1> message Done", "task_end Done"}},
		"it says nothing":   {of(firstThread, ends(1, "completed")), []string{"task_end"}},
		"it fails":          {of(firstThread, fails(1, `{"message":"no more"}`)), []string{"task_end no more failed"}},
		"it is stopped":     {of(firstThread, runs(1, "c", "ls"), ends(1, "interrupted")), []string{`call-1> tool_use Bash {"command":"ls"}`, "call-1> tool_result Codex did not stop this command, which may still run failed", "call-1> task_start local_bash ls", "task_end failed stopped"}},
		"it never finishes": {of(firstThread, tells("item/agentMessage/delta", `{"turnId":"turn-1","itemId":"m","delta":"Half"}`), ends(1, "interrupted")), []string{"call-1> message Half", "task_end failed stopped"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{}, script(begins(1), spawns("call-1", firstThread, "first"), says(1, "Started"), ends(1, "completed"), gate, tt.steps))
			r.send("go")
			lines, _ := r.untilKind(chat.KindTurnEnd)
			same(t, "the turn", lines, script("user go", spawned("call-1", "first"), "message Started", "turn_end"))
			if r.idle() {
				t.Error("the host is idle while a subagent works")
			}
			r.open()
			lines, end := r.untilKind(chat.KindTurnEnd)
			same(t, "the end", lines, append(tt.want, "turn_end"))
			if !end.Quiet {
				t.Error("the work ends with a turn")
			}
			r.endsIdle()
		})
	}
	t.Run("it is stopped before its turn", func(t *testing.T) {
		t.Parallel()
		r := start(t, agent.Launch{}, script(begins(1), acts("call-1", "started", firstThread, "first"), acts("call-2", "interrupted", firstThread, "first"), ends(1, "completed")))
		r.send("go")
		lines, _ := r.untilKind(chat.KindTurnEnd)
		same(t, "the turn", lines, script("user go", spawned("call-1", "first"), `tool_use interrupt_agent {"to":"first"}`, "task_end failed stopped", "tool_result", "turn_end"))
		r.endsIdle()
	})
	t.Run("codex ends", func(t *testing.T) {
		t.Parallel()
		r := start(t, agent.Launch{}, script(begins(1), spawns("call-1", firstThread, "first"), of(firstThread, counts(1, 100, 100), waitsToRun(0, "c", "ls")), ends(1, "completed"), gate, `{"dir":"exit","code":1}`))
		r.send("go")
		r.untilKind(chat.KindTurnEnd)
		r.open()
		lines, _ := r.untilKind(chat.KindExit)
		if !slices.Contains(lines, "call-1> tool_result Codex ended before this did failed") || !slices.Contains(lines, "task_end failed stopped") {
			t.Errorf("the end of codex:\n%s", strings.Join(lines, "\n"))
		}
		if used := r.logged(chat.KindUsage); len(used) != 1 || used[0].Agent != "call-1" {
			t.Errorf("the tokens = %+v, want the subagent's", used)
		}
	})
}

func TestASubagentOfASubagent(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), spawns("call-1", firstThread, "first"),
		of(firstThread, acts("call-2", "started", secondThread, "first/inner")), of(secondThread, started(1), waitsToRun(0, "c", "ls")),
		ends(1, "completed"), of(firstThread, says(1, "Outer"), ends(1, "completed")), gets(0, yes),
		of(secondThread, ran(1, "c", "ls", 0), says(1, "Inner"), ends(1, "completed"))))
	r.send("go")
	r.untilLine(`call-1> tool_use Agent {"description":"first/inner","model":"codex/gpt-6-luna"}`)
	lines, asked := r.untilKind(chat.KindApproval)
	same(t, "the inner one", lines, []string{"call-1> task_start local_agent first/inner", "call-1> tool_result", `call-2> tool_use Bash {"command":"ls"}`, "call-2> approval"})
	lines = r.untilLine("task_end Outer")
	same(t, "the outer one", lines, []string{"turn_end", "call-1> message Outer", "task_end Outer"})
	if r.idle() {
		t.Error("the host is idle while the inner one works")
	}
	r.answer(asked.ID, true, "")
	lines, _ = r.untilKind(chat.KindTurnEnd)
	same(t, "the end", lines, []string{"answer allow", "call-2> tool_result", "call-2> message Inner", "call-1> task_end Inner", "turn_end"})
	r.endsIdle()
}

// Codex tells of each thread apart, so a subagent may begin before the item that names it.
func TestASubagentMayBeginBeforeItIsNamed(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), of(firstThread, started(1), waitsToRun(0, "c", "ls")), acts("call-1", "started", firstThread, "first"),
		gets(0, no), of(firstThread, ends(1, "completed")), ends(1, "completed")))
	r.send("go")
	lines, asked := r.untilKind(chat.KindApproval)
	same(t, "the start", lines, script("user go", spawned("call-1", "first"), []string{`call-1> tool_use Bash {"command":"ls"}`, "call-1> approval"}))
	r.answer(asked.ID, false, "")
	r.untilKind(chat.KindTurnEnd)
	r.endsIdle()
}

func TestAThreadThatNothingNamesIsStopped(t *testing.T) {
	t.Parallel()
	const (
		unseen   = "note Codex ran a subagent that it did not name, so the chat does not show what it did. Orchestrator stops it and its commands"
		goesOn   = "note Codex did not stop a subagent, which may still work"
		mayStill = "note Codex did not stop this command, which may still run: `serve`"
		unlisted = "note Codex did not say which commands run of a subagent that it did not name, so some may still run"
	)
	list := asks(3, "thread/backgroundTerminals/list", fmt.Sprintf(`{"threadId":%q}`, firstThread))
	slow := []string{"codex does not end the turn", "codex does not end a command", "codex does not answer what runs"}
	over := of(firstThread, ends(1, "interrupted"))
	for name, tt := range map[string]struct {
		access thread.Access
		steps  []string
		want   []string
	}{
		"it asks":                         {thread.Supervised, script(of(firstThread, waitsToRun(0, "c", "ls")), stops(2, firstThread), answers(2, `{}`), gets(0, no), finds(3, firstThread)), nil},
		"with Full":                       {thread.Full, script(stops(2, firstThread), answers(2, `{}`), finds(3, firstThread)), []string{unseen}},
		"its commands end":                {thread.Full, script(stops(2, firstThread), answers(2, `{}`), over, finds(3, firstThread, "serve", "watch"), kills(4, firstThread, "serve"), kills(5, firstThread, "watch"), answers(4, killed), answers(5, killed)), []string{unseen}},
		"its turn is over":                {thread.Full, script(of(firstThread, ends(1, "completed")), finds(2, firstThread, "serve"), kills(3, firstThread, "serve"), answers(3, killed)), []string{unseen}},
		"a command goes on":               {thread.Supervised, script(stops(2, firstThread), answers(2, `{}`), finds(3, firstThread, "serve", "watch"), kills(4, firstThread, "serve"), kills(5, firstThread, "watch"), answers(4, `{"terminated":false}`), answers(5, killed)), []string{mayStill}},
		"codex refuses at first":          {thread.Supervised, script(stops(2, firstThread), refuses(2, "no active turn to interrupt"), stops(3, firstThread), answers(3, `{}`), finds(4, firstThread, "serve"), kills(5, firstThread, "serve"), answers(5, killed)), nil},
		"its turn ends at a refusal":      {thread.Supervised, script(stops(2, firstThread), over, refuses(2, "no active turn to interrupt"), finds(3, firstThread, "serve"), kills(4, firstThread, "serve"), answers(4, killed)), nil},
		"codex does not end the turn":     {thread.Supervised, script(stops(2, firstThread), finds(3, firstThread)), []string{goesOn}},
		"codex does not say what runs":    {thread.Supervised, script(stops(2, firstThread), answers(2, `{}`), list, refuses(3, "thread not found")), []string{unlisted}},
		"codex does not answer what runs": {thread.Supervised, script(stops(2, firstThread), answers(2, `{}`), list), []string{unlisted}},
		"codex does not end a command":    {thread.Supervised, script(stops(2, firstThread), answers(2, `{}`), finds(3, firstThread, "serve", "watch"), kills(4, firstThread, "serve"), kills(5, firstThread, "watch"), answers(5, killed)), []string{mayStill}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			limits := Provider{nameLimit: 10 * time.Millisecond, stopLimit: 5 * time.Second}
			if slices.Contains(slow, name) {
				limits.stopLimit = 300 * time.Millisecond
			}
			r := start(t, agent.Launch{Access: tt.access}, script(begins(1), of(firstThread, started(1)), tt.steps, gate, ends(1, "completed")), with(limits))
			r.send("go")
			var lines []string
			for _, note := range tt.want {
				lines = append(lines, r.untilLine(note)...)
			}
			r.open()
			end, _ := r.untilKind(chat.KindTurnEnd)
			same(t, "the turn", append(lines, end...), script("user go", tt.want, "turn_end"))
			r.endsIdle()
		})
	}
}

func TestAThreadThatEndedInTimeHasNoNoteAtTheLimit(t *testing.T) {
	t.Parallel()
	const limit = 200 * time.Millisecond
	r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), of(firstThread, started(1)), stops(2, firstThread), answers(2, `{}`), finds(3, firstThread, "serve"), kills(4, firstThread, "serve"), answers(4, killed), ends(1, "completed")),
		with(Provider{nameLimit: 10 * time.Millisecond, stopLimit: limit}))
	r.send("go")
	r.untilKind(chat.KindTurnEnd)
	time.Sleep(2 * limit)
	r.endsIdle()
	if notes := r.logged(chat.KindNote); len(notes) > 0 {
		t.Errorf("the owner reads %+v", notes)
	}
}

// The turn of the agent that wakes a subagent of an earlier run may end before that one's begins.
func TestAWokenSubagentThatBeginsAfterTheTurnHasItsRow(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Resume: codextest.Thread}, script(begins(1), acts("call-1", "interacted", firstThread, "first"), ends(1, "completed"), gate, of(firstThread, started(1), says(1, "Work"), ends(1, "completed"))))
	r.send("go")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the turn", lines, []string{"user go", `tool_use message_agent {"to":"first"}`, `tool_use Agent {"description":"first","model":"codex/gpt-6-luna"}`, "tool_result", "tool_result", "task_end", "turn_end"})
	r.open()
	lines, _ = r.untilKind(chat.KindTurnEnd)
	same(t, "the subagent", lines, []string{"task_start local_agent first", "call-1#agent> message Work", "task_end Work", "turn_end"})
	r.endsIdle()
}

func TestASubagentOfAnEarlierRunThatStartsNoTurnShowsNoWork(t *testing.T) {
	t.Parallel()
	mailed := []string{`tool_use message_agent {"to":"first"}`, `tool_use Agent {"description":"first","model":"codex/gpt-6-luna"}`, "tool_result", "tool_result", "task_end"}
	stopped := []string{`tool_use interrupt_agent {"to":"first"}`, "tool_result"}
	for name, tt := range map[string]struct{ steps, want []string }{
		"a message that waits": {acts("call-1", "interacted", firstThread, "first"), mailed},
		"an interrupt":         {acts("call-1", "interrupted", firstThread, "first"), stopped},
		"a turn told before its item, after an interrupt": {
			script(acts("call-0", "interrupted", firstThread, "first"), of(firstThread, started(1)), acts("call-1", "interacted", firstThread, "first"), of(firstThread, ends(1, "completed"))),
			script(stopped, mailed, "task_start local_agent first", "task_end"),
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{Resume: codextest.Thread}, script(begins(1), tt.steps, ends(1, "completed")))
			r.send("go")
			lines, _ := r.untilKind(chat.KindTurnEnd)
			same(t, "the turn", lines, script("user go", tt.want, "turn_end"))
			r.endsIdle()
		})
	}
}

// Codex takes an idle subagent out of its memory for a new one, which ends its commands with no word of their end.
func TestTheCommandsOfASubagentEndWhenCodexUnloadsIt(t *testing.T) {
	t.Parallel()
	status := func(to string) string { return tells("thread/status/changed", `{"status":{"type":"`+to+`"}}`) }
	r := start(t, agent.Launch{}, script(begins(1), spawns("call-1", firstThread, "first"), runs(1, "own", "watch"), ends(1, "completed"), of(firstThread, runs(1, "server", "serve"), ends(1, "completed"), status("idle")), gate,
		of(firstThread, status("notLoaded"), ran(1, "server", "serve", -1)), ran(1, "own", "watch", 0)))
	r.send("go")
	r.untilKind(chat.KindTurnEnd)
	r.untilKind(chat.KindTurnEnd)
	if ended := r.logged(chat.KindTaskEnd); len(ended) != 1 || ended[0].ID != "call-1" {
		t.Errorf("before codex unloads it, the ends are %+v", ended)
	}
	r.open()
	lines := r.untilLine("task_end")
	same(t, "the ends", lines, []string{"call-1> task_end failed stopped", "task_end"})
	r.endsIdle()
}

// A yes or a no that needs nobody has the script's answer. Every other ask waits for the owner, whose no it is.
func TestWhoAnswersAnAskOfASubagent(t *testing.T) {
	t.Parallel()
	command := asksToRun(0, "c", "/bin/zsh -c 'make install'")
	edit := []string{itemStarts(1, newFile), asking(0, changeAsk, `{"itemId":"f"}`)}
	permission := asking(0, permissionAsk, `{"itemId":"p","permissions":{"network":{"enabled":true},"fileSystem":null}}`)
	server := asking(0, serverAsk, `{"serverName":"other","_meta":{"codex_approval_kind":"mcp_tool_call","tool_name":"x"}}`)
	issue := asksToRun(0, "c", `/bin/zsh -c 'gh issue create --title "A bug"'`)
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
		"a command that needs no ask":   {thread.Read, []string{issue}, false, yes},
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
				told = []string{injects(2, firstThread, "first", prompts.ReadRefused()), answers(2, `{}`)}
			}
			r := start(t, agent.Launch{Access: tt.access}, script(begins(1), spawns("call-1", firstThread, "first"), ends(1, "completed"), of(firstThread, tt.ask), told, gets(0, tt.want), of(firstThread, ends(1, "completed"))))
			r.send("go")
			r.untilKind(chat.KindTurnEnd)
			if tt.owner {
				_, asked := r.untilKind(chat.KindApproval)
				if asked.Agent != "call-1" {
					t.Errorf("the approval is of the agent %q", asked.Agent)
				}
				r.answer(asked.ID, false, "")
			}
			lines, _ := r.untilKind(chat.KindTurnEnd)
			if slices.Contains(lines, "call-1> approval") {
				t.Errorf("the owner is asked too: %q", lines)
			}
			r.endsIdle()
		})
	}
}

func TestASubagentAsksForAToolAsItsThread(t *testing.T) {
	t.Parallel()
	for tool, owner := range map[string]bool{"threads": false, "show": true, "track": true} {
		t.Run(tool, func(t *testing.T) {
			t.Parallel()
			launch, server := withServer(t, agent.Launch{Access: thread.Read})
			r := start(t, launch, script(begins(1), spawns("call-1", firstThread, "first"), ends(1, "completed"), of(firstThread, callsServer(server, tool, `{"action":"accept","content":{}}`), ends(1, "completed"))))
			r.send("go")
			r.untilKind(chat.KindTurnEnd)
			if owner {
				_, asked := r.untilKind(chat.KindApproval)
				if asked.Tool != "mcp__orchestrator__"+tool || asked.Agent != "call-1" {
					t.Errorf("the approval is %+v", asked)
				}
				r.answer(asked.ID, true, "")
			}
			if lines, _ := r.untilKind(chat.KindTurnEnd); slices.Contains(lines, "call-1> approval") {
				t.Errorf("the owner is asked: %q", lines)
			}
		})
	}
}

func TestWhatTheOwnerReadsOfASubagentsAsk(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), spawns("call-1", firstThread, "first"), ends(1, "completed"),
		of(firstThread, asking(0, permissionAsk, `{"itemId":"p","cwd":"/work","reason":"To fetch","permissions":{"network":{"enabled":true}}}`), asksToRun(1, "c", "/bin/zsh -c 'curl x'"),
			gets(0, `{"permissions":{"network":{"enabled":true}},"scope":"turn"}`), gets(1, yes), ends(1, "completed"))))
	r.send("go")
	_, rights := r.untilKind(chat.KindApproval)
	same(t, "the notes of the permissions", append(rights.Notes, rights.Text), []string{"Holds until the turn of this subagent ends", `Asked for in "/work"`, "To fetch"})
	_, command := r.untilKind(chat.KindApproval)
	same(t, "the notes of the command", append(command.Notes, command.Text), []string{"Runs outside the sandbox", `Runs in "/work"`, "May I?"})
	r.answer(rights.ID, true, "")
	r.answer(command.ID, true, "")
	r.untilLine("task_end")
	r.endsIdle()
}

func TestASubagentAsksTheOwnerAQuestion(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Full}, script(begins(1), spawns("call-1", firstThread, "first"), ends(1, "completed"),
		of(firstThread, asking(0, questionAsk, twoQuestions)), gets(0, `{"answers":{"colour":{"answers":["Blue"]}}}`),
		of(firstThread, asking(1, questionAsk, twoQuestions)), injects(2, firstThread, "first", "not now"), answers(2, `{}`), gets(1, `{"answers":{}}`), of(firstThread, ends(1, "completed"))))
	r.send("go")
	_, asked := r.untilKind(chat.KindApproval)
	r.answerWith(asked.ID, `{"answers":{"Which colour?":"Blue"}}`)
	lines, asked := r.untilKind(chat.KindApproval)
	if lines[1] != "call-1> tool_result Answered" {
		t.Errorf("after the answer: %q", lines)
	}
	r.answer(asked.ID, false, "not now")
	lines, _ = r.untilKind(chat.KindTurnEnd)
	same(t, "after the no", lines, []string{"answer deny", "call-1> tool_result Not answered failed", "task_end", "turn_end"})
}

// One message of the owner's denies all that waits.
func TestEachSubagentReadsAReasonOnce(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), spawns("call-1", firstThread, "first"), spawns("call-2", secondThread, "second"), ends(1, "completed"),
		of(firstThread, asksToRun(0, "c", "ls"), asksToRun(1, "d", "ls")), of(secondThread, asksToRun(2, "e", "ls")),
		`{"dir":"out","msg":{"id":3,"method":"thread/inject_items","params":{"threadId":"`+firstThread+`"}}}`, `{"dir":"out","msg":{"id":4,"method":"thread/inject_items","params":{"threadId":"`+secondThread+`"}}}`,
		gets(1, no), refuses(3, "it is gone"), gets(0, no), answers(4, `{}`), gets(2, no),
		of(firstThread, ends(1, "completed")), of(secondThread, ends(1, "completed"))))
	r.send("go")
	for range 3 {
		r.untilKind(chat.KindApproval)
	}
	r.send("not now")
	r.untilLine("task_end")
	r.untilLine("task_end")
	r.endsIdle()
}

func TestAnAskOfASubagentThatNoLongerWaitsGoes(t *testing.T) {
	t.Parallel()
	for name, gone := range map[string][]string{
		"codex withdraws it":            {tells("serverRequest/resolved", `{"requestId":0}`)},
		"the turn of the subagent ends": {ends(1, "interrupted")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), spawns("call-1", firstThread, "first"), of(firstThread, asksToRun(0, "c", "ls")), asksToRun(1, "d", "ls"), gate, of(firstThread, gone), gate, gets(1, yes), ends(1, "completed")))
			r.send("go")
			_, first := r.untilKind(chat.KindApproval)
			_, own := r.untilKind(chat.KindApproval)
			r.open()
			if _, went := r.untilKind(chat.KindCancel); went.ID != first.ID {
				t.Errorf("%s went, want %s", went.ID, first.ID)
			}
			r.answer(own.ID, true, "")
			r.open()
			r.untilKind(chat.KindTurnEnd)
		})
	}
	t.Run("an ask after its turn is refused", func(t *testing.T) {
		t.Parallel()
		r := start(t, agent.Launch{Access: thread.Full}, script(begins(1), spawns("call-1", firstThread, "first"), of(firstThread, ends(1, "completed"), asksToRun(0, "c", "ls")), gets(0, no), ends(1, "completed")))
		r.send("go")
		r.untilKind(chat.KindTurnEnd)
	})
}

// A stop ends the turn of the thread's own agent, as with Claude. What its subagents run and ask goes on.
func TestAStopLeavesTheSubagents(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), spawns("call-1", firstThread, "first"), of(firstThread, runs(1, "long", "sleep 9"), waitsToRun(0, "c", "ls")), runs(1, "own", "serve"),
		interrupted(2, 1), terminates(3, "p-own"), answers(3, `{"terminated":true}`), `{"dir":"none"}`, gate, gets(0, yes),
		of(firstThread, ran(1, "c", "ls", 0), ran(1, "long", "sleep 9", 0), says(1, "Done"), ends(1, "completed"))))
	r.send("go")
	_, asked := r.untilKind(chat.KindApproval)
	r.untilLine(`tool_use Bash {"command":"serve"}`)
	r.interrupt()
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the stop", lines, []string{"interrupt", "tool_result Stopped failed", "turn_end failed"})
	if r.idle() {
		t.Error("the host is idle while the subagent works")
	}
	r.answer(asked.ID, true, "")
	r.open()
	lines, _ = r.untilKind(chat.KindTurnEnd)
	same(t, "the subagent", lines, []string{"answer allow", "call-1> tool_result", "call-1> tool_result", "call-1> message Done", "task_end Done", "turn_end"})
	r.endsIdle()
}

func TestACommandThatOutlivesItsSubagentGoesOn(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, script(begins(1), spawns("call-1", firstThread, "first"), ends(1, "completed"), of(firstThread, runs(1, "server", "serve"), ends(1, "completed")), gate, of(firstThread, ran(1, "server", "serve", 1))))
	r.send("go")
	r.untilKind(chat.KindTurnEnd)
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the end of the subagent", lines, []string{`call-1> tool_use Bash {"command":"serve"}`, "call-1> tool_result Still runs in the background", "call-1> task_start local_bash serve", "task_end", "turn_end"})
	r.endsIdle()
	r.open()
	lines, _ = r.untilKind(chat.KindTaskEnd)
	same(t, "the end of the server", lines, []string{"call-1> task_end Exit code 1 failed"})
	r.endsIdle()
}

// Codex keeps the subagents of a thread, which the thread's own agent may wake once the owner has lowered the access.
func TestASubagentHasTheAccessThatItsThreadHasNow(t *testing.T) {
	t.Parallel()
	change := []string{itemStarts(1, newFile), asking(0, changeAsk, `{"itemId":"f"}`)}
	r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), spawns("call-1", firstThread, "first"), of(firstThread, change, gets(0, yes), ends(1, "completed")), ends(1, "completed"),
		begins(2), itemStarts(2, `{"type":"subAgentActivity","id":"call-2","kind":"interacted","agentThreadId":"`+firstThread+`","agentPath":"/root/first"}`),
		of(firstThread, started(1), change), injects(3, firstThread, "first", prompts.ReadRefused()), answers(3, `{}`), gets(0, no), of(firstThread, ends(1, "completed")), ends(2, "completed")))
	r.send("go")
	_, asked := r.untilKind(chat.KindApproval)
	if err := host.SetMode(r.ctx(), r.socket, "plan"); err == nil {
		t.Error("the access changes while a subagent works")
	}
	r.answer(asked.ID, true, "")
	r.untilKind(chat.KindTurnEnd)
	r.setMode("plan")
	r.send("go on")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the turn", lines, []string{
		"user go on", `tool_use message_agent {"to":"first"}`, "tool_result", "task_start local_agent first",
		`call-1> tool_use Write {"content":"one\n","file_path":"/work/a"}`, "call-1> tool_result The turn ended before this did failed", "task_end", "turn_end",
	})
	r.endsIdle()
}

// Codex may start a turn of its own once a subagent ended. It is a turn like any other for what it asks and for the
// message that waits.
func TestATurnThatCodexStartsAfterASubagent(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Read}, script(begins(1), spawns("call-1", firstThread, "first"), ends(1, "completed"), gate, of(firstThread, ends(1, "completed")), started(2),
		steers(2, 2, 2), answers(2, `{}`), itemStarts(2, newFile), strings.ReplaceAll(asking(0, changeAsk, `{"itemId":"f"}`), "turn-1", "turn-2"), gets(0, no),
		asks(3, "turn/steer", `{"clientUserMessageId":"why"}`), answers(3, `{}`), echoes(2, 2), itemStarts(2, `{"type":"userMessage","id":"why","clientId":"why"}`), says(2, "Both"), ends(2, "completed")))
	r.send("go")
	r.untilKind(chat.KindTurnEnd)
	r.open()
	r.untilLine("task_end")
	r.send("and this")
	lines, _ := r.until(func(e chat.Event) bool { return e.Kind == chat.KindTurnEnd && !e.Quiet })
	if !slices.Contains(lines, "message Both") || slices.Contains(lines, "approval") {
		t.Errorf("the turn: %q", lines)
	}
	r.endsIdle()
}

// totals are the tokens that each agent used on each model.
func (r *run) totals() map[string]int64 {
	r.t.Helper()
	sums := map[string]int64{}
	for _, e := range r.logged(chat.KindUsage) {
		var tokens usage.Tokens
		if err := json.Unmarshal(e.Input, &tokens); err != nil {
			r.t.Fatal(err)
		}
		sums[e.Agent+" "+e.Model] += tokens.Total()
	}
	return sums
}

func TestTheTokensOfEachAgentCountOnce(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Model: "codex/gpt-5.6-luna"}, recorded(t, "subagents"))
	r.send("go")
	r.until(func(e chat.Event) bool { return e.Quiet && e.Kind == chat.KindTurnEnd })
	want := map[string]int64{" codex/gpt-5.6-luna": 34664, "call-1 codex/gpt-6-luna": 22296, "call-2 codex/gpt-6-luna": 22296}
	if got := r.totals(); !maps.Equal(got, want) {
		t.Errorf("the tokens are %v, want %v", got, want)
	}

	// Codex counts on from the run before, for the thread and for the subagent it wakes.
	launch, server := withServer(t, agent.Launch{Access: thread.Full, Resume: codextest.Thread})
	steps := recorded(t, "woken")
	for i := range steps {
		steps[i] = strings.NewReplacer(codextest.Server, server, no, yes).Replace(steps[i])
	}
	r = start(t, launch, steps)
	r.send("go")
	r.untilKind(chat.KindTurnEnd)
	want = map[string]int64{" codex/gpt-6-luna": 12978 + 13013 + 13118, "call-1#agent ": 12283 + 12355 + 12464 + 12560 + 12630}
	if got := r.totals(); !maps.Equal(got, want) {
		t.Errorf("the tokens after a sleep are %v, want %v", got, want)
	}
}

// The first count of an agent in a run may be one of an earlier run, which only a turn that the plan refuses shows.
func TestARefusedTurnTakesNoTokensOfAnotherAgent(t *testing.T) {
	t.Parallel()
	const own, its = " codex/gpt-6-luna", "call-1#agent codex/gpt-6-luna"
	begun := script(begins(1), counts(1, 5000, 900), acts("call-1", "interacted", firstThread, "first"), of(firstThread, started(1), counts(1, 4000, 800)))
	for name, tt := range map[string]struct {
		ends []string
		want map[string]int64
	}{
		"the subagent's":   {script(of(firstThread, fails(1, noQuota)), ends(1, "completed")), map[string]int64{own: 900}},
		"the thread's own": {script(of(firstThread, ends(1, "completed")), fails(1, noQuota)), map[string]int64{its: 800}},
		"none":             {script(of(firstThread, ends(1, "completed")), ends(1, "completed")), map[string]int64{own: 900, its: 800}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := start(t, agent.Launch{Resume: codextest.Thread}, script(begun, tt.ends))
			r.send("go")
			r.untilKind(chat.KindTurnEnd)
			if got := r.totals(); !maps.Equal(got, tt.want) {
				t.Errorf("the tokens are %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAnEditEndsTheSubagents(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, script(begins(1), spawns("call-1", firstThread, "first"), acts("call-2", "started", secondThread, "second"),
		of(firstThread, runs(1, "server", "serve"), ends(1, "completed")), of(secondThread, started(1), ends(1, "completed")), ends(1, "completed"),
		lookup(2, page(nil, held("turn-1", "userMessage", "u-1", "a"))), reverts(3, 1), of(secondThread, started(1), unnamed("own", "watch")), answers(3, `{}`),
		finds(4, firstThread, "serve"), stops(5, secondThread), answers(5, `{}`), kills(6, firstThread, "serve"), answers(6, killed), finds(7, secondThread, "watch"), kills(8, secondThread, "watch"), answers(8, killed),
		of(secondThread, ends(1, "interrupted")), of(firstThread, ran(1, "server", "serve", -1)), replied(9, "OK")))
	id := r.send("a")
	r.untilKind(chat.KindTurnEnd)
	r.edit(id, "a")
	r.untilWrote("thread/backgroundTerminals/terminate", 2)
	r.send("b")
	lines := r.untilLine("message OK")
	var ended []string
	for _, line := range lines {
		if strings.Contains(line, "task_end") || strings.HasPrefix(line, "note") {
			ended = append(ended, line)
		}
	}
	slices.Sort(ended)
	same(t, "the ends", ended, []string{"call-1> task_end failed stopped", "task_end failed stopped"})
	r.untilKind(chat.KindTurnEnd)
	r.endsIdle()
}

// Codex names no process of a command that needed an approval, and such a command runs outside the sandbox.
func TestAnEditEndsTheCommandsThatSubagentsLeft(t *testing.T) {
	t.Parallel()
	list := asks(4, "thread/backgroundTerminals/list", fmt.Sprintf(`{"threadId":%q}`, firstThread))
	const mayStill = "Codex did not stop this command, which may still run: `serve`"
	for name, tt := range map[string]struct {
		revert string
		steps  []string
		want   string
	}{
		"codex ends it":                {answers(3, `{}`), script(finds(4, firstThread, "serve"), kills(5, firstThread, "serve"), answers(5, killed)), ""},
		"codex refuses the edit":       {refuses(3, "thread x changed while it was being reverted"), script(finds(4, firstThread, "serve"), kills(5, firstThread, "serve"), answers(5, killed)), ""},
		"it has ended":                 {answers(3, `{}`), finds(4, firstThread), ""},
		"codex cannot end it":          {answers(3, `{}`), script(finds(4, firstThread, "serve"), kills(5, firstThread, "serve"), answers(5, `{"terminated":false}`)), mayStill},
		"codex refuses to end it":      {answers(3, `{}`), script(finds(4, firstThread, "serve"), kills(5, firstThread, "serve"), refuses(5, "no")), mayStill},
		"codex does not say what runs": {answers(3, `{}`), []string{list, refuses(4, "no")}, mayStill},
		"codex does not answer":        {answers(3, `{}`), []string{list}, mayStill},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			limits := Provider{stopLimit: 5 * time.Second}
			if name == "codex does not answer" {
				limits.stopLimit = 50 * time.Millisecond
			}
			r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), spawns("call-1", firstThread, "first"), of(firstThread, unnamed("server", "serve"), ends(1, "completed")), ends(1, "completed"),
				lookup(2, page(nil, held("turn-1", "userMessage", "u-1", "a"))), reverts(3, 1), tt.revert, tt.steps, logs("ready")), with(limits))
			id := r.send("a")
			r.untilKind(chat.KindTurnEnd)
			if _, err := host.Rewind(r.ctx(), r.socket, id, ""); (err != nil) != (name == "codex refuses the edit") {
				t.Errorf("the edit: %v", err)
			}
			r.untilLogged("ready")
			if tt.want != "" {
				r.untilKind(chat.KindNote)
			}
			var notes string
			for _, e := range r.logged(chat.KindNote) {
				notes += e.Text
			}
			if notes != tt.want {
				t.Errorf("the owner reads %q, want %q", notes, tt.want)
			}
			if ended := r.logged(chat.KindTaskEnd); len(ended) != 2 || ended[1].ID != "server" || ended[1].Stop != chat.TaskStopped {
				t.Errorf("task ends = %+v, want the last one of the command", ended)
			}
			r.endsIdle()
		})
	}
}

func TestAnEditHasNoNoteOfASubagentThatLeftNoCommand(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), spawns("call-1", firstThread, "first"), of(firstThread, ends(1, "completed")), ends(1, "completed"),
		lookup(2, page(nil, held("turn-1", "userMessage", "u-1", "a"))), reverts(3, 1), answers(3, `{}`), asks(4, "thread/backgroundTerminals/list", fmt.Sprintf(`{"threadId":%q}`, firstThread)), refuses(4, "thread not found"), logs("ready")))
	id := r.send("a")
	r.untilKind(chat.KindTurnEnd)
	r.edit(id, "a")
	r.untilLogged("ready")
	if notes := r.logged(chat.KindNote); len(notes) > 0 {
		t.Errorf("the owner reads %+v", notes)
	}
}

// Codex names the call of a server's tool in no ask for it, so the same call of two agents could mix.
func TestAnAskForAToolIsForTheCallOfItsAgent(t *testing.T) {
	t.Parallel()
	call := func(id string) string {
		return itemStarts(1, fmt.Sprintf(`{"type":"mcpToolCall","id":%q,"server":"other","tool":"x","arguments":{},"status":"inProgress"}`, id))
	}
	r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), spawns("call-1", firstThread, "first"), call("own"), of(firstThread, call("its"),
		asking(0, serverAsk, `{"serverName":"other","_meta":{"codex_approval_kind":"mcp_tool_call","tool_name":"x"}}`))))
	r.send("go")
	if _, asked := r.untilKind(chat.KindApproval); asked.Parent != "its" || asked.Agent != "call-1" {
		t.Errorf("the approval is %+v", asked)
	}
}

// The subagent may end its turn right after a no, so the reason has to be there before it.
func TestTheReasonOfADenialComesBeforeTheNo(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), spawns("call-1", firstThread, "first"), of(firstThread, asksToRun(0, "c", "ls")), injects(2, firstThread, "first", "not now"),
		gate, answers(2, `{}`), gets(0, no), ends(1, "completed")))
	r.send("go")
	_, asked := r.untilKind(chat.KindApproval)
	r.answer(asked.ID, false, "not now")
	r.untilWrote("thread/inject_items", 1)
	if got := r.wrote(""); len(got) > 0 {
		t.Errorf("codex has the answer %q before the reason", got)
	}
	r.open()
	r.untilKind(chat.KindTurnEnd)
}

func TestAStopOfTheThreadsOwnTurnRefusesNoSubagent(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Full}, script(begins(1), spawns("call-1", firstThread, "first"), asks(2, "turn/interrupt", `{"turnId":"turn-1"}`), of(firstThread, asksToRun(0, "c", "ls")), gets(0, yes), answers(2, `{}`), ends(1, "interrupted")))
	r.send("go")
	r.untilLine("tool_result")
	r.interrupt()
	r.untilKind(chat.KindTurnEnd)
}

func TestTheTextsAndTokensOfAgentsDoNotMix(t *testing.T) {
	t.Parallel()
	writes := func(text string) string {
		return tells("item/agentMessage/delta", `{"turnId":"turn-1","itemId":"msg-`+text+`","delta":"`+text+`"}`)
	}
	used := tells("thread/tokenUsage/updated", `{"turnId":"turn-1","tokenUsage":{"total":{"inputTokens":100},"last":{"inputTokens":100}}}`)
	r := start(t, agent.Launch{}, script(begins(1), spawns("call-1", firstThread, "first"), writes("Own"), used, of(firstThread, writes("Its"), used, ends(1, "interrupted")), used, says(1, "Own"), ends(1, "completed")))
	r.send("go")
	var live, whole, tokens []string
	r.until(func(e chat.Event) bool {
		switch e.Kind {
		case chat.KindDelta:
			live = append(live, e.Agent+"> "+e.Text)
		case chat.KindMessage:
			whole = append(whole, e.Agent+"> "+e.Text)
		case chat.KindUsage:
			tokens = append(tokens, e.Agent)
		}
		return e.Kind == chat.KindTurnEnd
	})
	same(t, "the live text", live, []string{"> Own"})
	same(t, "the messages", whole, []string{"call-1> Its", "> Own"})
	same(t, "the counts", tokens, []string{"", "call-1"})
}
