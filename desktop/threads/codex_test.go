package threads_test

import (
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nednella/orchestrator/desktop/chat"
	"github.com/nednella/orchestrator/desktop/internal/apptest"
	"github.com/nednella/orchestrator/desktop/threads"
	"github.com/nednella/orchestrator/internal/bus"
	chatlog "github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/prompts"
)

const luna = "codex/gpt-6-luna"

func startCodex(t *testing.T, h *apptest.Harness, prompt, effort, access string) threads.Thread {
	t.Helper()
	s, err := h.NewThread("work", prompt, luna, effort, access)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// tellAndHear sends the text to a codex thread, whose stand-in answers with it.
func tellAndHear(t *testing.T, h *apptest.Harness, id, text string) {
	t.Helper()
	if _, err := h.ChatSend(id, text); err != nil {
		t.Fatal(err)
	}
	said(t, h, id, "You said: "+text)
}

func TestACodexThreadKeepsItsConversationOverASleep(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startCodex(t, h, "hello", "low", "supervised")
	said(t, h, s.ID, "You said: hello")
	wantProvider(t, h, s.ID, "codex", 1)
	if row, _ := h.Thread(s.ID); row.Model != luna || row.Effort != "low" {
		t.Errorf("the row = %+v", row)
	}
	var opened struct {
		Model  string
		Prompt string `json:"developerInstructions"`
		Config struct {
			Servers map[string]struct{ Env map[string]string } `json:"mcp_servers"`
		}
	}
	if err := json.Unmarshal([]byte(params(t, h, s.ID, "thread/start")), &opened); err != nil {
		t.Fatal(err)
	}
	if opened.Model != "gpt-6-luna" || !strings.HasPrefix(opened.Prompt, prompts.Base("request_user_input")) || strings.Contains(opened.Prompt, "AskUserQuestion") {
		t.Errorf("codex opened %s with the prompt %q", opened.Model, opened.Prompt)
	}
	if len(opened.Config.Servers) != 1 {
		t.Fatalf("codex got the servers %v, want orchestrator's", opened.Config.Servers)
	}
	token := ""
	for _, server := range opened.Config.Servers {
		if token = server.Env["ORCHESTRATOR_MCP_TOKEN"]; token == "" || server.Env["ORCHESTRATOR_TOOL_LIMIT"] != "" {
			t.Errorf("the tools' server has the environment %v, want a token and no limit", server.Env)
		}
	}
	launch, tools := startFiles(h, s.ID)
	for _, path := range []string{launch, tools} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v, %v, want a private file", path, info, err)
		}
	}
	ps, err := exec.Command("ps", "-axwwE", "-o", "command=").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{token, "You run in an orchestrator thread"} {
		for line := range strings.Lines(string(ps)) {
			if strings.Contains(line, s.ID) && !strings.Contains(line, "orchestrator mcp") && strings.Contains(line, secret) {
				t.Errorf("a command line or an environment holds %q", secret)
			}
		}
	}

	sleep(t, h, s.ID)
	startFilesGone(t, h, s.ID)
	if err := h.SetEffort(s.ID, "high"); err != nil {
		t.Fatal(err)
	}
	wake(t, h, s.ID)
	tellAndHear(t, h, s.ID, "again")
	rec, _ := bus.ReadState(h.State, s.ID)
	if _, err := os.Stat(filepath.Join(h.State, "codex", "sessions", rec.Conversation+".json")); err != nil {
		t.Errorf("the conversation is not in the test's own CODEX_HOME: %v", err)
	}
	if resumed := params(t, h, s.ID, "thread/resume"); rec.Conversation == "" || !strings.Contains(resumed, `"threadId":"`+rec.Conversation+`"`) {
		t.Errorf("thread/resume = %s, want the conversation %q", resumed, rec.Conversation)
	}
	if turn := params(t, h, s.ID, "turn/start"); !strings.Contains(turn, `"effort":"high"`) {
		t.Errorf("the turn = %s, want the effort high", turn)
	}
	if err := h.SetEffort(s.ID, "low"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.ChatSend(s.ID, "what was said"); err != nil {
		t.Fatal(err)
	}
	said(t, h, s.ID, "hello, again")
	if turn := params(t, h, s.ID, "turn/start"); !strings.Contains(turn, `"effort":"low"`) {
		t.Errorf("the turn = %s, want the effort low", turn)
	}
}

func TestACodexThreadRunsAtTheLevelOfItsModel(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	for name, list := range map[string]bool{"before the models are listed": false, "after": true} {
		if list {
			if _, err := h.Models("codex"); err != nil {
				t.Fatal(err)
			}
			if got := h.DefaultModel("codex/gpt-5.6-luna"); got.Effort != "low" {
				t.Errorf("the menu's level = %q, want low", got.Effort)
			}
		}
		s, err := h.NewThread("work", "hello", "codex/gpt-5.6-luna", "", "supervised")
		if err != nil {
			t.Fatal(err)
		}
		said(t, h, s.ID, "You said: hello")
		if row, _ := h.Thread(s.ID); row.Effort != "low" {
			t.Errorf("%s: the row's level = %q, want low", name, row.Effort)
		}
	}
}

func TestTheOwnerAnswersForACodexThread(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startCodex(t, h, "approvals", "low", "supervised")
	answer := func(tool string, allow bool, why string) {
		t.Helper()
		var waits chat.Pending
		eventually(t, "the approval of "+tool, func() bool {
			pending := h.ChatPending()
			i := slices.IndexFunc(pending, func(p chat.Pending) bool { return p.ID == s.ID })
			if i < 0 {
				return false
			}
			waits = pending[i]
			return strings.Contains(string(waits.Input), tool) && stateOf(h, s.ID) == "waiting"
		})
		if err := h.ChatAnswer(s.ID, waits.Request, allow, why); err != nil {
			t.Fatal(err)
		}
	}
	answer("a.txt", true, "")
	answer("touch b.txt", false, "use the file name c.txt")
	answer("touch c.txt", true, "")
	eventually(t, "the turn's end", func() bool { return turnEnds(h, s.ID) == 1 && stateOf(h, s.ID) == "idle" })
	if reason := params(t, h, s.ID, "turn/steer"); !strings.Contains(reason, "use the file name c.txt") {
		t.Errorf("codex got %s, want the reason", reason)
	}
}

func TestTheOwnerAnswersForASubagentOfACodexThread(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startCodex(t, h, "told", "low", "supervised")
	eventually(t, "the subagent's approval", func() bool { return len(h.ChatPending()) == 1 })
	if waits := h.ChatPending()[0]; waits.Tool != "Bash" || waits.Summary != "touch reason.txt" {
		t.Errorf("the approval = %+v", waits)
	}
	if _, err := h.ChatSend(s.ID, "Reply with the one word ORANGE."); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the end of all", func() bool { return turnEnds(h, s.ID) == 1 && stateOf(h, s.ID) == "idle" })
	var its []string
	for _, e := range logged(t, h, s.ID, chatlog.KindMessage) {
		if e.Agent != "" {
			its = append(its, e.Text)
		}
	}
	if !slices.Contains(its, "ORANGE") {
		t.Errorf("the subagent said %q, want what the owner told it", its)
	}
}

func TestACodexThreadCallsAnOrchestratorToolUnasked(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startCodex(t, h, "server", "low", "read")
	said(t, h, s.ID, "pear")
	calls := logged(t, h, s.ID, chatlog.KindToolUse)
	if len(calls) != 1 || calls[0].Tool != "mcp__orchestrator__threads" || len(logged(t, h, s.ID, chatlog.KindApproval)) > 0 {
		t.Errorf("the calls = %+v, want one that nobody was asked for", calls)
	}
}

// What codex runs with no sandbox ends with the run that had Full access, so only a change to or from Full is a restart.
func TestACodexThreadChangesItsAccess(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startCodex(t, h, "hello", "low", "read")
	said(t, h, s.ID, "You said: hello")
	for _, tt := range []struct {
		access, sandbox, note string
		runs                  int
	}{
		{"full", "dangerFullAccess", prompts.Write(), 2},
		{"supervised", "readOnly", "", 3},
		{"read", "readOnly", prompts.Read(), 3},
	} {
		if err := h.SetAccess(s.ID, tt.access); err != nil {
			t.Fatalf("SetAccess %s: %v", tt.access, err)
		}
		text := "now " + tt.access
		heard := "You said: " + text
		if tt.note != "" {
			heard = "You said: " + prompts.AccessChange(tt.note, text)
		}
		if _, err := h.ChatSend(s.ID, text); err != nil {
			t.Fatal(err)
		}
		said(t, h, s.ID, heard)
		if turn := params(t, h, s.ID, "turn/start"); !strings.Contains(turn, `"type":"`+tt.sandbox+`"`) {
			t.Errorf("%s: the turn = %s, want the sandbox %s", tt.access, turn, tt.sandbox)
		}
		wantProvider(t, h, s.ID, "codex", tt.runs)
	}
	resumed := h.AgentRequests(t, s.ID, "thread/resume")
	if began := h.AgentRequests(t, s.ID, "thread/start"); len(began) != 1 || len(resumed) != 2 {
		t.Errorf("codex began %d conversations and resumed one %d times, want 1 and 2", len(began), len(resumed))
	}
}

func TestACodexThatCannotRunFailsTheStartWithItsReason(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ variable, value, want string }{
		"too old":    {"FAKE_CODEX_VERSION", "0.179.2", "Codex 0.179.2 is too old for orchestrator: run `codex update` in a terminal"},
		"signed out": {"FAKE_CODEX_ACCOUNT", `{"account":null,"requiresOpenaiAuth":true}`, "Codex is not signed in: run `codex login` in a terminal"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := apptest.New(t)
			repoFixture(t, h)
			h.CodexAs(t, map[string]string{tt.variable: tt.value})
			if models, err := h.Models("codex"); models != nil || err == nil || err.Error() != tt.want {
				t.Errorf("the menu shows %v, %v, want %q", models, err, tt.want)
			}
			s, err := h.NewThread("work", "hello", luna, "", "supervised")
			if err == nil || err.Error() != tt.want || s.Start != threads.StartFailed {
				t.Fatalf("the start = %+v, %v, want it failed with %q", s, err, tt.want)
			}
			h.CodexAs(t, nil)
			if models, err := h.Models("codex"); err != nil || len(models) != 2 {
				t.Errorf("the menu shows %v, %v once codex can run", models, err)
			}
			if err := h.RetryThreadStart(s.ID); err != nil {
				t.Fatal(err)
			}
			said(t, h, s.ID, "You said: hello")
			if got := len(h.AgentRequests(t, s.ID, "turn/start")); got != 1 {
				t.Errorf("codex got the first message %d times", got)
			}
		})
	}
}

// showsReply waits until the thread's log holds a reply with the text, in a turn that may go on.
func showsReply(t *testing.T, h *apptest.Harness, id, text string) {
	t.Helper()
	eventually(t, "the reply "+text, func() bool {
		return slices.ContainsFunc(logged(t, h, id, chatlog.KindMessage), func(e chatlog.Event) bool { return e.Text == text })
	})
}

func TestACodexForkGoesOnFromTheReply(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startCodex(t, h, "one", "low", "supervised")
	said(t, h, s.ID, "You said: one")
	one := logged(t, h, s.ID, chatlog.KindMessage)[0]
	two := tell(t, h, s.ID, "two")
	if _, err := h.ChatSend(s.ID, "keep working"); err != nil {
		t.Fatal(err)
	}
	showsReply(t, h, s.ID, "Working")
	working := logged(t, h, s.ID, chatlog.KindMessage)[2]

	fork := forkAt(t, h, s.ID, one.UUID)
	eventually(t, "the fork's conversation in its state file", func() bool { rec, _ := bus.ReadState(h.State, fork.ID); return rec.Conversation != "" })
	sleep(t, h, fork.ID)
	wake(t, h, fork.ID)
	holds(t, h, fork.ID, "one")
	if turn := params(t, h, fork.ID, "turn/start"); !strings.Contains(turn, "This thread is a fork of the thread") {
		t.Errorf("the first turn = %s, want the text that the thread is a fork", turn)
	}
	token := func(id string) string {
		_, tools := startFiles(h, id)
		data, err := os.ReadFile(tools)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if token(s.ID) == token(fork.ID) {
		t.Error("the fork has the token of the thread")
	}
	holds(t, h, forkAt(t, h, s.ID, two.UUID).ID, "one, two")
	again := forkAt(t, h, fork.ID, tell(t, h, fork.ID, "three").UUID)
	holds(t, h, again.ID, "one, what was said, three")

	rows := len(h.Threads().List())
	if _, err := h.ForkThread(s.ID, working.UUID); err == nil || err.Error() != "Fork when the turn ends" {
		t.Errorf("a fork at the turn that runs = %v", err)
	}
	if state := stateOf(h, s.ID); state != "working" || len(h.Threads().List()) != rows {
		t.Errorf("the thread is %s with %d rows, want it working with %d", state, len(h.Threads().List()), rows)
	}
	if err := h.ChatInterrupt(s.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the turn's end", func() bool { return turnEnds(h, s.ID) == 3 })
	sleep(t, h, s.ID)
	holds(t, h, forkAt(t, h, s.ID, working.UUID).ID, "one, two, keep working")
	wake(t, h, s.ID)
	holds(t, h, s.ID, "one, two, keep working")
}

func TestAMessageThatJoinedACodexTurnGoesWithIt(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startCodex(t, h, "one", "low", "supervised")
	said(t, h, s.ID, "You said: one")
	if _, err := h.ChatSend(s.ID, "wait for more"); err != nil {
		t.Fatal(err)
	}
	showsReply(t, h, s.ID, "Waiting")
	tell(t, h, s.ID, "second")
	replies, messages := logged(t, h, s.ID, chatlog.KindMessage), logged(t, h, s.ID, chatlog.KindUser)
	if len(replies) != 3 || len(messages) != 3 {
		t.Fatalf("replies = %+v, messages = %+v, want three of each", replies, messages)
	}

	fork := forkAt(t, h, s.ID, replies[1].UUID)
	if got := logged(t, h, fork.ID, chatlog.KindMessage); len(got) != 3 || fork.ForkAt != replies[2].UUID {
		t.Errorf("the fork at %s shows the replies %+v, want all of the turn", fork.ForkAt, got)
	}
	holds(t, h, fork.ID, "one, wait for more, second")

	if _, err := h.RewindTo(s.ID, messages[2].ID, false); err == nil || !strings.HasPrefix(err.Error(), "This message joined a turn that already ran") {
		t.Errorf("an edit of the message that joined = %v", err)
	}
	if text, err := h.RewindTo(s.ID, messages[1].ID, false); err != nil || text != "wait for more" {
		t.Fatalf("RewindTo = %q, %v", text, err)
	}
	holds(t, h, s.ID, "one")
}

func TestACodexSideChatStartsWhileTheThreadWorks(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startCodex(t, h, "one", "low", "supervised")
	said(t, h, s.ID, "You said: one")
	if _, err := h.ChatSend(s.ID, "keep working"); err != nil {
		t.Fatal(err)
	}
	showsReply(t, h, s.ID, "Working")
	side, err := h.SideChatStart(s.ID, "what was said")
	if err != nil {
		t.Fatal(err)
	}
	said(t, h, side.ID, "one")
	if state := stateOf(h, s.ID); state != "working" {
		t.Errorf("the thread is %s after its side chat's start, want working", state)
	}
}

func TestACodexThreadGoesBackToBeforeAMessage(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startCodex(t, h, "one", "low", "supervised")
	said(t, h, s.ID, "You said: one")
	gone := tell(t, h, s.ID, "two")
	tell(t, h, s.ID, "three")
	messages := logged(t, h, s.ID, chatlog.KindUser)
	conversation := func() string {
		rec, _ := bus.ReadState(h.State, s.ID)
		return rec.Conversation
	}
	was := conversation()
	if off := h.RewindOff(s.ID); off != "" {
		t.Errorf("Edit from here is off: %s", off)
	}

	if text, err := h.RewindTo(s.ID, messages[1].ID, false); err != nil || text != "two" {
		t.Fatalf("RewindTo = %q, %v", text, err)
	}
	if _, err := h.ForkThread(s.ID, gone.UUID); err == nil || err.Error() != "That message is not in the thread's chat" {
		t.Errorf("a fork at a reply the edit took back = %v", err)
	}
	holds(t, h, s.ID, "one")
	wantProvider(t, h, s.ID, "codex", 1)

	// The thread is asleep, and wakes for the edit.
	sleep(t, h, s.ID)
	if text, err := h.RewindTo(s.ID, messages[0].ID, false); err != nil || text != "one" {
		t.Fatalf("RewindTo the first message = %q, %v", text, err)
	}
	h.App.Stop()
	second := h.Restart(t)
	sleep(t, second, s.ID)
	wake(t, second, s.ID)
	holds(t, second, s.ID, "nothing")
	if now := conversation(); was == "" || now != was {
		t.Errorf("the conversation is %q after the edits, want %q still", now, was)
	}
}

func TestAChangeToCodexIsAsFarBackAsItGoes(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startAgy(t, h, "one", "supervised")
	said(t, h, s.ID, "You said: one")
	before := logged(t, h, s.ID, chatlog.KindMessage)[0]
	change(t, h, s.ID, luna)
	after := tell(t, h, s.ID, "two")
	tell(t, h, s.ID, "three")
	messages := logged(t, h, s.ID, chatlog.KindUser)

	if _, err := h.ForkThread(s.ID, before.UUID); err == nil || err.Error() != "This reply is from before the thread changed to Codex, so a fork cannot start there" {
		t.Errorf("a fork before the change = %v", err)
	}
	if _, err := h.RewindTo(s.ID, messages[0].ID, false); err == nil || !strings.HasSuffix(err.Error(), "This message is from before the thread changed to Codex, so the chat cannot go back to it") {
		t.Errorf("an edit before the change = %v", err)
	}
	fork := forkAt(t, h, s.ID, after.UUID)
	if got := tell(t, h, fork.ID, "what was said"); !strings.HasSuffix(got.Text, "two") {
		t.Errorf("the fork holds %q, want it to end with two", got.Text)
	}
	if _, err := h.RewindTo(s.ID, messages[1].ID, false); err != nil {
		t.Fatal(err)
	}
	tell(t, h, s.ID, "two again")
	wantHistory(t, params(t, h, s.ID, "turn/start"), "one", "two again")
}

func TestACodexForkAndAnEditCountWhatTheyUseThemselves(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startCodex(t, h, "one", "low", "supervised")
	said(t, h, s.ID, "You said: one")
	reply := tell(t, h, s.ID, "two")
	countedAs(t, h, s.ID, luna, 220)

	fork := forkAt(t, h, s.ID, reply.UUID)
	tell(t, h, fork.ID, "three")
	eventually(t, "the fork's own tokens on its row", func() bool {
		row, _ := h.Thread(fork.ID)
		return row.Tokens == 110
	})

	if _, err := h.RewindTo(s.ID, logged(t, h, s.ID, chatlog.KindUser)[1].ID, false); err != nil {
		t.Fatal(err)
	}
	tell(t, h, s.ID, "two")
	eventually(t, "the tokens of the thread's three turns", func() bool {
		row, _ := h.Thread(s.ID)
		return row.Tokens == 330
	})
}

func TestTheTokensOfCodexsSubagentsCountOnce(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startCodex(t, h, "subagents", "low", "full")
	const all = 34_664 + 2*22_296
	countedAs(t, h, s.ID, luna, all)
	sleep(t, h, s.ID)
	wake(t, h, s.ID)
	tellAndHear(t, h, s.ID, "again")
	countedAs(t, h, s.ID, luna, all+110)

	fork := forkAt(t, h, s.ID, logged(t, h, s.ID, chatlog.KindMessage)[0].UUID)
	tellAndHear(t, h, fork.ID, "on")
	eventually(t, "the fork's own tokens on its row", func() bool {
		row, _ := h.Thread(fork.ID)
		return row.Tokens == 110
	})
	h.App.Stop()
	eventually(t, "the same tokens after a restart", func() bool {
		led, err := h.Restart(t).Ledger(1, "")
		return err == nil && led.Totals.Tokens == all+220
	})
}

// Codex does not say which model a subagent of an earlier run has.
func TestTheTokensOfAWokenSubagentCountUnderNoModel(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startCodex(t, h, "woken", "low", "supervised")
	answered := ""
	for _, allow := range []bool{true, true, false} {
		eventually(t, "the subagent's next approval", func() bool {
			waits := h.ChatPending()
			if len(waits) == 0 || waits[0].Request == answered {
				return false
			}
			answered = waits[0].Request
			return true
		})
		if err := h.ChatAnswer(s.ID, answered, allow, ""); err != nil {
			t.Fatal(err)
		}
	}
	const own, its = 12_978 + 13_013 + 13_118, 12_283 + 12_355 + 12_464 + 12_560 + 12_630
	eventually(t, "all the tokens on the row", func() bool {
		row, _ := h.Thread(s.ID)
		return row.Tokens == own+its
	})
	if row, _ := h.Thread(s.ID); row.Model != luna || row.Unpriced != own+its {
		t.Errorf("the row = %+v, want its own model and no token with a price", row)
	}
	eventually(t, "the tokens of each in the ledger", func() bool {
		led, err := h.Ledger(1, "")
		got := map[string]int64{}
		for _, m := range led.Usage.ByModel {
			got[m.Model] = m.Tokens
		}
		return err == nil && maps.Equal(got, map[string]int64{luna: own, "": its})
	})
}

func TestACodexThreadCountsItsTokensOnce(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startCodex(t, h, "hello", "low", "supervised")
	countedAs(t, h, s.ID, luna, 110)
	// The recorded turn makes two model calls.
	if _, err := h.ChatSend(s.ID, "server"); err != nil {
		t.Fatal(err)
	}
	countedAs(t, h, s.ID, luna, 110+23_306)
	if _, err := h.ChatSend(s.ID, "keep working"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the turn that goes on", func() bool { return stateOf(h, s.ID) == "working" && len(h.AgentRequests(t, s.ID, "turn/start")) == 3 })
	if err := h.ChatInterrupt(s.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the turn's end", func() bool { return turnEnds(h, s.ID) == 3 })
	sleep(t, h, s.ID)
	wake(t, h, s.ID)
	tellAndHear(t, h, s.ID, "again")
	total := int64(110 + 23_306 + 110 + 110)
	countedAs(t, h, s.ID, luna, total)
	h.App.Stop()
	countedAs(t, h.Restart(t), s.ID, luna, total)
}

func TestAThreadGoesThroughAllItsAgents(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startClaude(t, h, "the word is plum", "supervised")

	change(t, h, s.ID, luna)
	wantAgent(t, h, s.ID, "codex", luna)
	if start := logged(t, h, s.ID, chatlog.KindStart)[1]; start.Model != luna || start.ProviderLabel != "Codex" {
		t.Errorf("the start = %+v, want it to name the agent and the model", start)
	}
	tell(t, h, s.ID, "second")
	wantHistory(t, params(t, h, s.ID, "turn/start"), "the word is plum", "second")
	tell(t, h, s.ID, "third")
	noHistory(t, params(t, h, s.ID, "turn/start"))

	change(t, h, s.ID, neon)
	tell(t, h, s.ID, "fourth")
	wantHistory(t, lastPrompt(t, h, s.ID), "the word is plum", "You said: third", "fourth")

	change(t, h, s.ID, luna)
	tell(t, h, s.ID, "fifth")
	wantHistory(t, params(t, h, s.ID, "turn/start"), "the word is plum", `[user]\nfourth`, "fifth")
	if got := len(h.AgentRequests(t, s.ID, "thread/start")); got != 2 {
		t.Errorf("codex began %d conversations, want one after each change", got)
	}

	change(t, h, s.ID, "haiku")
	converse(t, h, s.ID, "claude-2", "sixth")
	wantHistory(t, lastLine(t, h, s.ID), "the word is plum", `[user]\nfifth`, "sixth")
	if got, want := runsOf(t, h, s.ID), []string{"claude", "codex*", "agy*", "codex*", "claude*"}; !slices.Equal(got, want) {
		t.Errorf("the runs = %q, want %q", got, want)
	}
}

func TestACodexThatDoesNotStartLeavesTheThreadAsItWas(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startClaude(t, h, "one", "supervised")
	h.CodexAs(t, map[string]string{"FAKE_CODEX_ACCOUNT": `{"account":null,"requiresOpenaiAuth":true}`})
	if err := h.SetModel(s.ID, luna); err == nil || err.Error() != "Codex did not start, so this thread stays on Claude: Codex is not signed in: run `codex login` in a terminal" {
		t.Errorf("SetModel = %v", err)
	}
	wantAgent(t, h, s.ID, "claude", "haiku")
	eventually(t, "claude resuming its conversation", resumes(t, h, s.ID, "claude-1"))
	tell(t, h, s.ID, "two")
	noHistory(t, lastLine(t, h, s.ID))

	// The other way round, codex goes on with its own conversation.
	h.CodexAs(t, nil)
	on := startCodex(t, h, "hello", "low", "supervised")
	said(t, h, on.ID, "You said: hello")
	h.AgyAs(t, map[string]string{"FAKE_AGY_VERSION": "1.0.0"})
	if err := h.SetModel(on.ID, neon); err == nil || !strings.HasPrefix(err.Error(), "Antigravity did not start, so this thread stays on Codex: ") {
		t.Errorf("SetModel = %v", err)
	}
	wantAgent(t, h, on.ID, "codex", luna)
	if _, err := h.ChatSend(on.ID, "what was said"); err != nil {
		t.Fatal(err)
	}
	said(t, h, on.ID, "hello")
}
