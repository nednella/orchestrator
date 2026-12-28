package threads_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nednella/orchestrator/desktop/internal/apptest"
	"github.com/nednella/orchestrator/desktop/threads"
	"github.com/nednella/orchestrator/internal/bus"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/prompts"
	"github.com/nednella/orchestrator/internal/thread"
)

const neon = "agy/gemini-4-neon"

func startAgy(t *testing.T, h *apptest.Harness, prompt, access string) threads.Thread {
	t.Helper()
	s, err := h.NewThread("work", prompt, neon, "low", access)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// said waits until the thread's log holds a reply with the text and the app has taken in the end of its turn.
func said(t *testing.T, h *apptest.Harness, id, text string) {
	t.Helper()
	path, _ := hostFiles(h, id)
	eventually(t, "the reply "+text, func() bool {
		events, _ := chat.ReadLog(path, 0, chat.KindMessage)
		return slices.ContainsFunc(events, func(e chat.Event) bool { return e.Text == text })
	})
	eventually(t, "the turn's end", func() bool {
		ends, _ := chat.ReadLog(path, 0, chat.KindTurnEnd)
		rec, _ := bus.ReadState(h.State, id)
		return len(ends) > 0 && rec.Observed >= ends[len(ends)-1].Seq && stateOf(h, id) == "idle"
	})
}

func sleep(t *testing.T, h *apptest.Harness, id string) {
	t.Helper()
	if err := h.SettleThread(id); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the thread asleep", func() bool { return stateOf(h, id) == "settled" })
}

func wake(t *testing.T, h *apptest.Harness, id string) {
	t.Helper()
	if _, err := h.WakeThread(id); err != nil {
		t.Fatal(err)
	}
}

// startFiles are the files that hand the thread's host its launch and the tools' server its token.
func startFiles(h *apptest.Harness, id string) (launch, tools string) {
	_, socket := hostFiles(h, id)
	return strings.TrimSuffix(socket, ".sock") + ".launch.json", strings.TrimSuffix(socket, ".sock") + ".mcp.json"
}

// params are the parameters of the last request of the method that the thread's agy got.
func params(t *testing.T, h *apptest.Harness, id, method string) string {
	t.Helper()
	requests := h.AgyRequests(t, id, method)
	if len(requests) == 0 {
		t.Fatalf("agy got no %s", method)
	}
	return string(requests[len(requests)-1].Params)
}

func TestARowShowsTheEffortAgyPicks(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s, err := h.NewThread("work", "hello", neon, "", "supervised")
	if err != nil {
		t.Fatal(err)
	}
	effortIs := func(want, picked string) {
		t.Helper()
		eventually(t, "the effort "+want, func() bool {
			row, _ := h.Thread(s.ID)
			rec, _ := bus.ReadState(h.State, s.ID)
			return row.Effort == want && rec.Effort == picked
		})
	}
	levels := func() (sent []string) {
		t.Helper()
		for _, r := range h.AgyRequests(t, s.ID, "session/set_config_option") {
			var p struct{ ConfigID, Value string }
			if err := json.Unmarshal(r.Params, &p); err != nil {
				t.Fatal(err)
			}
			if p.ConfigID == "thought_level" {
				sent = append(sent, p.Value)
			}
		}
		return sent
	}
	// A wake returns before agy has its session, whose options are set once a reply comes.
	wakeAndSay := func(text string) {
		t.Helper()
		wake(t, h, s.ID)
		if _, err := h.ChatSend(s.ID, text); err != nil {
			t.Fatal(err)
		}
		said(t, h, s.ID, "You said: "+text)
	}
	effortIs("high", "")
	said(t, h, s.ID, "You said: hello")

	sleep(t, h, s.ID)
	effortIs("high", "")
	wakeAndSay("again")
	effortIs("high", "")
	if got := levels(); len(got) > 0 {
		t.Errorf("agy got the levels %q, want none: nobody picked one", got)
	}

	if err := h.SetEffort(s.ID, "low"); err != nil {
		t.Fatal(err)
	}
	effortIs("low", "low")
	sleep(t, h, s.ID)
	wakeAndSay("once more")
	effortIs("low", "low")
	if got := levels(); !slices.Equal(got, []string{"low", "low"}) {
		t.Errorf("agy got the levels %q, want the picked one at the change and at the wake", got)
	}
}

func TestAWakeLeavesOutAnEffortTheModelNoLongerTakes(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	// Any effort passes until agy has listed its models.
	s, err := h.NewThread("work", "hello", neon, "medium", "supervised")
	if err != nil {
		t.Fatal(err)
	}
	said(t, h, s.ID, "You said: hello")
	if _, err := h.Models("agy"); err != nil {
		t.Fatal(err)
	}
	sleep(t, h, s.ID)
	wake(t, h, s.ID)
	if rec, _ := bus.ReadState(h.State, s.ID); rec.Effort != "" {
		t.Errorf("the thread woke with the effort %q, which its model does not take", rec.Effort)
	}
}

func TestAnAntigravityThreadKeepsItsConversationOverASleep(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startAgy(t, h, "hello", "supervised")
	said(t, h, s.ID, "You said: hello")
	wantProvider(t, h, s.ID, "agy", 1)
	if row, _ := h.Thread(s.ID); row.Model != neon || row.Effort != "low" || row.Tokens != 0 || row.Cost != 0 {
		t.Errorf("the row = %+v", row)
	}
	var opened struct {
		Meta struct {
			Antigravity struct{ SystemPrompt struct{ Append string } }
		} `json:"_meta"`
	}
	if err := json.Unmarshal([]byte(params(t, h, s.ID, "session/new")), &opened); err != nil {
		t.Fatal(err)
	}
	if prompt := opened.Meta.Antigravity.SystemPrompt.Append; !strings.HasPrefix(prompt, prompts.Base("ask_question")) || strings.Contains(prompt, "AskUserQuestion") {
		t.Errorf("the system prompt = %q", prompt)
	}

	launch, tools := startFiles(h, s.ID)
	for _, path := range []string{launch, tools} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v, %v, want a private file", path, info, err)
		}
	}
	data, err := os.ReadFile(tools)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Servers map[string]struct{ Env map[string]string } `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	server := config.Servers["orchestrator"].Env
	if server["ORCHESTRATOR_TOOL_LIMIT"] != "3m0s" {
		t.Errorf("the tools' server has the environment %v, want agy's limit in it", server)
	}
	ps, err := exec.Command("ps", "-axwwE", "-o", "command=").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{server["ORCHESTRATOR_MCP_TOKEN"], "You run in an orchestrator thread"} {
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
	if _, err := h.ChatSend(s.ID, "again"); err != nil {
		t.Fatal(err)
	}
	said(t, h, s.ID, "You said: again")
	if resumed := params(t, h, s.ID, "session/resume"); strings.Contains(resumed, "systemPrompt") || !strings.Contains(resumed, `"sessionId"`) {
		t.Errorf("session/resume = %s", resumed)
	}
	if set := params(t, h, s.ID, "session/set_config_option"); !strings.Contains(set, `"value":"high"`) {
		t.Errorf("the option set last = %s, want the effort high", set)
	}
	if err := h.SetEffort(s.ID, "low"); err != nil {
		t.Fatal(err)
	}
	if set := params(t, h, s.ID, "session/set_config_option"); !strings.Contains(set, `"value":"low"`) {
		t.Errorf("the option set last = %s, want the effort low", set)
	}
	if err := h.DeleteThread(s.ID, false); err != nil {
		t.Fatal(err)
	}
	startFilesGone(t, h, s.ID)
}

// A thread shows asleep once its tmux session is gone, while its host still waits for the agent to end.
func TestAWakeWaitsForTheHostThatEnds(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	h.AgyAs(t, map[string]string{"FAKE_AGY_LINGER": "2s"})
	s := startAgy(t, h, "hello", "supervised")
	said(t, h, s.ID, "You said: hello")
	tmuxRun(t, h, "kill-session", "-t", "="+s.ID)
	eventually(t, "the thread asleep", func() bool {
		h.Threads().Refresh()
		return stateOf(h, s.ID) == "settled"
	})
	wake(t, h, s.ID)
	if _, err := h.ChatSend(s.ID, "again"); err != nil {
		t.Fatal(err)
	}
	said(t, h, s.ID, "You said: again")
}

func TestAnAntigravityThreadChangesItsAccessWithoutARestart(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startAgy(t, h, "hello", "read")
	said(t, h, s.ID, "You said: hello")
	for _, access := range []string{"full", "supervised", "read"} {
		if err := h.SetAccess(s.ID, access); err != nil {
			t.Fatalf("SetAccess %s: %v", access, err)
		}
	}
	wantProvider(t, h, s.ID, "agy", 1)

	sleep(t, h, s.ID)
	if err := h.SetAccess(s.ID, "full"); err != nil {
		t.Fatal(err)
	}
	h.AgyAs(t, map[string]string{"FAKE_AGY_DELAY": "1s"})
	wake(t, h, s.ID)
	if row, _ := h.Thread(s.ID); row.Access != thread.Full {
		t.Errorf("access = %s after the wake, want full", row.Access)
	}
	// The conversation keeps the system prompt it began with, which says the thread is Read. The message goes before agy
	// has its session, and tells it of the change once.
	if _, err := h.ChatSend(s.ID, "go on"); err != nil {
		t.Fatal(err)
	}
	said(t, h, s.ID, "You said: "+prompts.AccessChange(prompts.Write(), "go on"))
	if mode := params(t, h, s.ID, "session/set_mode"); !strings.Contains(mode, `"default"`) {
		t.Errorf("the mode set last = %s", mode)
	}

	sleep(t, h, s.ID)
	wake(t, h, s.ID)
	if _, err := h.ChatSend(s.ID, "and on"); err != nil {
		t.Fatal(err)
	}
	said(t, h, s.ID, "You said: and on")
}

func TestAnAntigravityThatCannotRunFailsTheStartWithItsReason(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, variable, value, want string
	}{
		{"too old", "FAKE_AGY_VERSION", "1.5.25", "Antigravity 1.5.25 is too old for orchestrator: run `agy update` in a terminal"},
		{"signed out", "FAKE_AGY_REFUSES", `session/new {"code":-32000,"message":"Authentication required"}`, "Antigravity is not signed in: run `agy login` in a terminal"},
		{"a model it does not have", "FAKE_AGY_REFUSES", `session/set_config_option {"code":-32602,"message":"Unknown model ID: gemini-4-neon"}`, "Unknown model ID: gemini-4-neon"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := apptest.New(t)
			repoFixture(t, h)
			h.AgyAs(t, map[string]string{tt.variable: tt.value})
			s, err := h.NewThread("work", "hello", neon, "", "supervised")
			if err == nil || err.Error() != tt.want {
				t.Fatalf("the start = %v, want %q", err, tt.want)
			}
			if s.Start != threads.StartFailed || s.FirstMessage != "hello" {
				t.Errorf("the row = %+v, want a failed start with its message", s)
			}
			startFilesGone(t, h, s.ID)

			h.AgyAs(t, nil)
			if err := h.RetryThreadStart(s.ID); err != nil {
				t.Fatal(err)
			}
			said(t, h, s.ID, "You said: hello")
			if got := len(h.AgyRequests(t, s.ID, "session/prompt")); got != 1 {
				t.Errorf("agy got the first message %d times", got)
			}

			// A wake does not wait for the session. An agy that ends before its host listens fails the wake itself.
			sleep(t, h, s.ID)
			refuses := strings.Replace(tt.value, "session/new", "session/resume", 1)
			h.AgyAs(t, map[string]string{tt.variable: refuses})
			if _, err := h.WakeThread(s.ID); err != nil && err.Error() != tt.want {
				t.Errorf("the wake = %v, want %q", err, tt.want)
			}
			asleepWith(t, h, s.ID, tt.want)

			h.AgyAs(t, map[string]string{tt.variable: refuses, "FAKE_AGY_DELAY": "1s"})
			sent, err := h.ChatSend(s.ID, "again")
			if err != nil {
				t.Fatal(err)
			}
			asleepWith(t, h, s.ID, tt.want)
			path, _ := hostFiles(h, s.ID)
			unsent, _ := chat.ReadLog(path, 0, chat.KindUnsent)
			if len(unsent) != 1 || unsent[0].ID != sent.ID || !unsent[0].Error {
				t.Errorf("unsent = %+v, want the message %s", unsent, sent.ID)
			}

			h.AgyAs(t, nil)
			wake(t, h, s.ID)
			if _, err := h.ChatSend(s.ID, "once more"); err != nil {
				t.Fatal(err)
			}
			said(t, h, s.ID, "You said: once more")
		})
	}
}

// asleepWith waits until the thread sleeps, and checks why its agent ended and that its start files are gone.
func asleepWith(t *testing.T, h *apptest.Harness, id, why string) {
	t.Helper()
	path, _ := hostFiles(h, id)
	eventually(t, "the thread asleep", func() bool { return stateOf(h, id) == "settled" })
	exits, _ := chat.ReadLog(path, 0, chat.KindExit)
	if last := exits[len(exits)-1]; last.Text != why || !last.Error {
		t.Errorf("the exit = %+v, want %q", last, why)
	}
	startFilesGone(t, h, id)
}

// startFilesGone checks that the files the thread started with are gone.
func startFilesGone(t *testing.T, h *apptest.Harness, id string) {
	t.Helper()
	launch, tools := startFiles(h, id)
	for _, path := range []string{launch, tools} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s stays: %v", path, err)
		}
	}
}

func TestAnAntigravityThatDoesNotAnswerHoldsUpNoOtherThread(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	repoFixture(t, h)
	open, err := h.StartThread("open", "")
	if err != nil {
		t.Fatal(err)
	}
	silent := startAgy(t, h, "hello", "supervised")
	said(t, h, silent.ID, "You said: hello")
	sleep(t, h, silent.ID)
	h.AgyAs(t, map[string]string{"FAKE_AGY_SILENT": "1"})

	others := func(when, access string) {
		t.Helper()
		asleep, err := h.StartThread("asleep", "")
		if err != nil {
			t.Fatal(err)
		}
		sleep(t, h, asleep.ID)
		for _, op := range []struct {
			name string
			run  func() error
		}{
			{"SetAccess", func() error { return h.SetAccess(open.ID, access) }},
			{"a wake", func() error { _, err := h.WakeThread(asleep.ID); return err }},
			{"Refresh", func() error { h.Threads().Refresh(); return nil }},
			{"a delete", func() error { return h.DeleteThread(asleep.ID, false) }},
			{"a child", func() error {
				_, err := h.Threads().CreateChild(t.Context(), threads.ChildOptions{Parent: open.ID, Task: "count", Access: thread.Read, Where: threads.WhereFolder})
				return err
			}},
		} {
			began := time.Now()
			if err := op.run(); err != nil {
				t.Errorf("%s %s: %v", op.name, when, err)
			}
			// The silent agy fails after 30 s.
			if took := time.Since(began); took > 8*time.Second {
				t.Errorf("%s took %v %s", op.name, took, when)
			}
		}
	}

	starting, err := h.NewThreadLaterOn(neon, "hello")
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "agy asked for its session", func() bool { return len(h.AgyRequests(t, starting.ID, "initialize")) == 1 })
	others("while an agy starts", "read")
	if row, _ := h.Thread(starting.ID); row.Start != threads.Starting {
		t.Errorf("the start = %q, want it still waiting", row.Start)
	}
	if err := h.CancelThreadStart(starting.ID); err != nil {
		t.Fatal(err)
	}
	startFilesGone(t, h, starting.ID)

	began := time.Now()
	wake(t, h, silent.ID)
	if took := time.Since(began); took > 8*time.Second {
		t.Errorf("the wake took %v", took)
	}
	changed := make(chan error, 1)
	go func() { changed <- h.SetAccess(silent.ID, "read") }()
	others("while an agy wakes", "supervised")
	select {
	case err := <-changed:
		t.Errorf("SetAccess of the silent thread = %v, want it to wait for the session", err)
	default:
	}
	if err := h.SettleThread(silent.ID); err != nil {
		t.Fatal(err)
	}
	<-changed
}

func TestTwoWakesAtOnceStartOneRun(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	h.AgyAs(t, map[string]string{"FAKE_AGY_LINGER": "1s"})
	s := startAgy(t, h, "hello", "supervised")
	said(t, h, s.ID, "You said: hello")
	tmuxRun(t, h, "kill-session", "-t", "="+s.ID)
	eventually(t, "the thread asleep", func() bool {
		h.Threads().Refresh()
		return stateOf(h, s.ID) == "settled"
	})
	errs := make(chan error, 2)
	for _, text := range []string{"one", "two"} {
		go func() { _, err := h.ChatSend(s.ID, text); errs <- err }()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	said(t, h, s.ID, "You said: one")
	said(t, h, s.ID, "You said: two")
	path, _ := hostFiles(h, s.ID)
	if starts, _ := chat.ReadLog(path, 0, chat.KindStart); len(starts) != 2 {
		t.Errorf("the thread ran %d times, want its start and one wake", len(starts))
	}
}

func TestTheStartFilesGoWithAnAgentThatEndsByItself(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	open, closed := startAgy(t, h, "hello", "supervised"), startAgy(t, h, "hello", "supervised")
	said(t, h, open.ID, "You said: hello")
	said(t, h, closed.ID, "You said: hello")
	tmuxRun(t, h, "kill-session", "-t", "="+open.ID)
	eventually(t, "the thread asleep", func() bool { return stateOf(h, open.ID) == "settled" })
	startFilesGone(t, h, open.ID)

	h.App.Stop()
	tmuxRun(t, h, "kill-session", "-t", "="+closed.ID)
	second := h.Restart(t)
	eventually(t, "the thread asleep after the restart", func() bool { return stateOf(second, closed.ID) == "settled" })
	startFilesGone(t, second, closed.ID)
}

func TestAMissingAntigravityIsNamed(t *testing.T) {
	t.Parallel()
	h := apptest.NewWith(t, apptest.Options{PathWithout: []string{"agy"}})
	if err := os.Remove(filepath.Join(h.ClaudeDir(), "agy")); err != nil {
		t.Fatal(err)
	}
	if list := h.Agents(); len(list) != 1 || list[0].Provider != "claude" {
		t.Errorf("agents = %+v, want Claude alone", list)
	}
	const want = "agy is not installed: install it or put it on PATH"
	if _, err := h.NewThread("work", "hello", neon, "", "supervised"); err == nil || err.Error() != want {
		t.Errorf("the start = %v, want %q", err, want)
	}
	if _, err := h.StartThread("work", ""); err != nil {
		t.Errorf("a thread on Claude: %v", err)
	}
}

func TestAntigravityThreadsOutliveTheApp(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	live, asleep := startAgy(t, h, "hello", "supervised"), startAgy(t, h, "hello", "supervised")
	said(t, h, live.ID, "You said: hello")
	said(t, h, asleep.ID, "You said: hello")
	sleep(t, h, asleep.ID)
	h.App.Stop()

	second := h.Restart(t)
	eventually(t, "the thread after the restart", func() bool { return stateOf(second, live.ID) == "idle" })
	if _, err := second.ChatSend(live.ID, "still there"); err != nil {
		t.Fatal(err)
	}
	said(t, second, live.ID, "You said: still there")
	wantProvider(t, second, live.ID, "agy", 1)
	wake(t, second, asleep.ID)
	if _, err := second.ChatSend(asleep.ID, "and you"); err != nil {
		t.Fatal(err)
	}
	said(t, second, asleep.ID, "You said: and you")
}

func TestAnAntigravityThreadGetsItsFirstMessagesImage(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s, err := h.NewThreadOn(neon, "look", startImage)
	if err != nil {
		t.Fatal(err)
	}
	said(t, h, s.ID, "You said: look")
	if prompt := params(t, h, s.ID, "session/prompt"); !strings.Contains(prompt, `"image/png"`) || !strings.Contains(prompt, startDot) {
		t.Errorf("session/prompt = %s, want the image in it", prompt)
	}
}

func TestAnAntigravityThreadAnswersToItsApprovals(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startAgy(t, h, "command", "supervised")
	eventually(t, "the approval", func() bool { return stateOf(h, s.ID) == "waiting" && len(h.ChatPending()) == 1 })
	if err := h.ChatAnswer(s.ID, h.ChatPending()[0].Request, true, ""); err != nil {
		t.Fatal(err)
	}
	said(t, h, s.ID, "done")

	if _, err := h.ChatSend(s.ID, "keep working"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the turn", func() bool { return stateOf(h, s.ID) == "working" && len(h.AgyRequests(t, s.ID, "session/prompt")) == 2 })
	if err := h.Interrupt(s.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the stop", func() bool { return stateOf(h, s.ID) == "idle" })
}

func TestWhatAntigravityCannotDoIsRefused(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s := startAgy(t, h, "hello", "supervised")
	said(t, h, s.ID, "You said: hello")
	if _, err := h.ForkThread(s.ID, "x"); err == nil || err.Error() != "Antigravity cannot fork a conversation" {
		t.Errorf("fork = %v", err)
	}
	if _, err := h.SideChatStart(s.ID, ""); err == nil || err.Error() != "Antigravity cannot start side chats" {
		t.Errorf("side chat = %v", err)
	}
	if off := h.RewindOff(s.ID); off != "Antigravity cannot rewind a conversation" {
		t.Errorf("RewindOff = %q", off)
	}
}
