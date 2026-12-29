package host

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"maps"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/claude"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/prompts"
	"github.com/nednella/orchestrator/internal/thread"
)

const fakeInit = `{"type":"system","subtype":"init","cwd":"/tmp/rec","session_id":"fake-session","model":"claude-haiku-5-5","permissionMode":"default"}`

// TestHelperFakeClaude is not a test: the host tests run this binary as Claude.
func TestHelperFakeClaude(t *testing.T) {
	if os.Getenv("ORC_FAKE_CLAUDE") != "1" {
		return
	}
	if os.Getenv("ORC_FAKE_IGNORE_TERM") == "1" {
		signal.Ignore(syscall.SIGTERM)
	}
	if pidFile := os.Getenv("ORC_FAKE_GRANDCHILD"); pidFile != "" {
		holder := exec.Command("sleep", "30")
		holder.Stdout = os.Stdout
		if err := holder.Start(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		os.WriteFile(pidFile, []byte(fmt.Sprint(holder.Process.Pid)), 0o600)
	}
	// Claude fails at its start on a flag it does not know; the flags it is given come after "--".
	if flag := os.Getenv("ORC_FAKE_REJECT"); flag != "" && slices.Contains(os.Args, flag) {
		if wait, err := time.ParseDuration(os.Getenv("ORC_FAKE_REJECT_AFTER")); err == nil {
			time.Sleep(wait)
		}
		fmt.Fprintf(os.Stderr, "error: unknown option '%s'\n", os.Getenv("ORC_FAKE_REJECT_NAMES"))
		os.Exit(1)
	}
	fakeClaude(os.Stdin, os.Stdout, os.Getenv("ORC_FAKE_STDIN"))
	os.Exit(0)
}

type fakeLine struct {
	Type    string `json:"type"`
	UUID    string `json:"uuid"`
	Message struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"message"`
	RequestID string `json:"request_id"`
	Request   struct {
		Subtype       string `json:"subtype"`
		Mode          string `json:"mode"`
		UserMessageID string `json:"user_message_id"`
		DryRun        bool   `json:"dry_run"`
		Target        string `json:"target_message_uuid"`
		LastSeen      string `json:"last_seen_user_message_uuid"`
	} `json:"request"`
	Response struct {
		RequestID string `json:"request_id"`
		Response  struct {
			Behavior string `json:"behavior"`
		} `json:"response"`
	} `json:"response"`
}

func (l fakeLine) text() string {
	for _, c := range l.Message.Content {
		if c.Type == "text" {
			return c.Text
		}
	}
	return ""
}

// fakeClaude acts as claude -p in stream-json mode with --replay-user-messages. "slow" waits up to 2 s for an
// interrupt; a message read meanwhile joins it at its end, and one read before an interrupt runs as a turn of its own
// after it, except "lost", which the interrupt drops. "late" ends its turn 300 ms after it starts and, a second later, runs the messages read meanwhile as a turn
// of its own, as Claude does with a message written during a turn's last step.
func fakeClaude(in io.Reader, out io.Writer, stdinLog string) {
	logf, err := os.OpenFile(stdinLog, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	defer logf.Close()
	print := func(v any) {
		b, _ := json.Marshal(v)
		out.Write(append(b, '\n'))
	}
	result := func(isError bool) {
		print(map[string]any{"type": "result", "subtype": "success", "is_error": isError, "total_cost_usd": 0.01})
	}
	// taken are the user messages the conversation holds, in order.
	var taken []fakeLine
	echo := func(l fakeLine) {
		taken = append(taken, l)
		if l.UUID != "" {
			print(map[string]any{"type": "user", "uuid": l.UUID, "isReplay": true, "message": map[string]any{"role": "user", "content": l.Message.Content}})
		}
	}
	turn := 0
	reply := func(text string) {
		turn++
		id := fmt.Sprintf("msg_%d", turn)
		print(map[string]any{"type": "stream_event", "api_message_id": id, "event": map[string]any{
			"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": text},
		}})
		print(map[string]any{"type": "assistant", "uuid": "u" + id, "message": map[string]any{
			"id": id, "role": "assistant", "content": []any{map[string]any{"type": "text", "text": text}},
		}})
	}
	// ownTurn runs messages Claude held past a turn's end as one turn of their own.
	ownTurn := func(held []fakeLine) {
		if len(held) == 0 {
			return
		}
		var texts []string
		for _, l := range held {
			echo(l)
			texts = append(texts, l.text())
		}
		reply(strings.Join(texts, " "))
		result(false)
	}
	// setMode answers a mode change as Claude does: a status line after the reply. With ORC_FAKE_REFUSE_MODE set it
	// refuses, with the reason Claude gives for bypassPermissions when it was not started with it allowed.
	setMode := func(l fakeLine) {
		if os.Getenv("ORC_FAKE_REFUSE_MODE") == "1" {
			print(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "error", "request_id": l.RequestID,
				"error": "Cannot set permission mode to bypassPermissions because the session was not launched with --dangerously-skip-permissions", "error_code": "bypass_not_launched"}})
			return
		}
		print(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": l.RequestID, "response": map[string]any{"mode": l.Request.Mode}}})
		print(map[string]any{"type": "system", "subtype": "status", "status": nil, "permissionMode": l.Request.Mode})
	}
	// usage answers get_usage as Claude Code 2.1.332 does, shortened; with ORC_FAKE_UNSUPPORTED set it does not know it.
	usage := func(l fakeLine) {
		if os.Getenv("ORC_FAKE_UNSUPPORTED") == "1" {
			print(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "error", "request_id": l.RequestID, "error": "Unsupported control request subtype: get_usage"}})
			return
		}
		print(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": l.RequestID, "response": map[string]any{
			"rate_limits": map[string]any{"seven_day": map[string]any{"utilization": 96, "resets_at": "2026-11-30T22:59:59+00:00"}},
		}}})
	}
	// rewind answers the rewind requests as Claude Code 2.1.332 does. Its files are the comma-separated paths in
	// ORC_FAKE_REWIND_FILES, into each of which a rewind that is not a dry run writes "before"; without the checkpoint
	// setting it kept no checkpoints. With ORC_FAKE_UNSUPPORTED set it knows neither request, with ORC_FAKE_HELD_ELSEWHERE
	// it holds a later message than any the host names, ORC_FAKE_REWIND_DELAY holds its answer to a conversation
	// rewind and ORC_FAKE_FILES_DELAY its answer to a rewind of the files that is not a dry run.
	rewind := func(l fakeLine) {
		answer := func(body map[string]any) {
			print(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": l.RequestID, "response": body}})
		}
		fail := func(text string) {
			print(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "error", "request_id": l.RequestID, "error": text}})
		}
		files := slices.DeleteFunc(strings.Split(os.Getenv("ORC_FAKE_REWIND_FILES"), ","), func(f string) bool { return f == "" })
		at := slices.IndexFunc(taken, func(m fakeLine) bool { return m.UUID == cmp.Or(l.Request.Target, l.Request.UserMessageID) })
		switch {
		case os.Getenv("ORC_FAKE_UNSUPPORTED") == "1":
			fail("Unsupported control request subtype: " + l.Request.Subtype)
		case l.Request.Subtype == "rewind_files" && os.Getenv("CLAUDE_CODE_ENABLE_SDK_FILE_CHECKPOINTING") != "1" && l.Request.DryRun:
			answer(map[string]any{"canRewind": false, "error": "File rewinding is not enabled."})
		case l.Request.Subtype == "rewind_files" && os.Getenv("CLAUDE_CODE_ENABLE_SDK_FILE_CHECKPOINTING") != "1":
			fail("File rewinding is not enabled.")
		case l.Request.Subtype == "rewind_files" && at < 0:
			fail("No file checkpoint found for this message.")
		case l.Request.Subtype == "rewind_files" && l.Request.DryRun:
			answer(map[string]any{"canRewind": true, "filesChanged": files, "insertions": 3, "deletions": 1})
		case l.Request.Subtype == "rewind_files":
			if wait, err := time.ParseDuration(os.Getenv("ORC_FAKE_FILES_DELAY")); err == nil {
				time.Sleep(wait)
			}
			for _, f := range files {
				os.WriteFile(f, []byte("before"), 0o600)
			}
			answer(map[string]any{"canRewind": true, "skippedLinks": 0})
		case at < 0:
			answer(map[string]any{"rewound": false, "error": "target not found", "reason": "target_not_found"})
		case l.Request.LastSeen != taken[len(taken)-1].UUID || os.Getenv("ORC_FAKE_HELD_ELSEWHERE") == "1":
			answer(map[string]any{"rewound": false, "error": "stale target", "reason": "stale_target"})
		default:
			if wait, err := time.ParseDuration(os.Getenv("ORC_FAKE_REWIND_DELAY")); err == nil {
				time.Sleep(wait)
			}
			text := taken[at].text()
			taken = taken[:at]
			answer(map[string]any{"rewound": true, "targetMessageUuid": l.Request.Target, "prefillText": text, "precedingAssistantUuid": "umsg_0"})
		}
	}
	fmt.Fprintln(out, fakeInit)
	if mode := os.Getenv("ORC_FAKE_MODE"); mode != "" {
		print(map[string]any{"type": "system", "subtype": "status", "status": nil, "permissionMode": mode})
	}

	lines := make(chan fakeLine)
	go func() {
		defer close(lines)
		r := bufio.NewReader(in)
		for {
			raw, err := r.ReadBytes('\n')
			if len(raw) > 0 {
				logf.Write(raw)
			}
			if err != nil {
				return
			}
			var l fakeLine
			if json.Unmarshal(raw, &l) == nil {
				lines <- l
			}
		}
	}()
	// during reads lines until stop, holding user messages and answering control requests, and reports whether an
	// interrupt came.
	during := func(stop <-chan time.Time) (held []fakeLine, interrupted bool) {
		for {
			select {
			case l, ok := <-lines:
				if !ok {
					return held, false
				}
				switch l.Type {
				case "user":
					held = append(held, l)
				case "control_request":
					if l.Request.Subtype == "get_usage" {
						usage(l)
						continue
					}
					if l.Request.Subtype == "apply_flag_settings" {
						print(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": l.RequestID}})
						continue
					}
					still := []string{}
					held = slices.DeleteFunc(held, func(h fakeLine) bool { return h.text() == "lost" })
					for _, h := range held {
						still = append(still, h.UUID)
					}
					print(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": l.RequestID, "response": map[string]any{"still_queued": still}}})
					if l.Request.Subtype == "interrupt" {
						return held, true
					}
				}
			case <-stop:
				return held, false
			}
		}
	}

	for l := range lines {
		switch l.Type {
		case "control_request":
			if l.Request.Subtype == "set_permission_mode" {
				setMode(l)
				continue
			}
			if strings.HasPrefix(l.Request.Subtype, "rewind_") {
				rewind(l)
				continue
			}
			if l.Request.Subtype == "get_usage" {
				usage(l)
				continue
			}
			if l.Request.Subtype == "apply_flag_settings" && os.Getenv("ORC_FAKE_REFUSE_FLAGS") == "1" {
				print(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "error", "request_id": l.RequestID,
					"error": "apply_flag_settings: ultracode is not available for this session (claude-haiku-4-5 does not support it)"}})
				continue
			}
			if l.Request.Subtype != "interrupt" {
				print(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": l.RequestID}})
				continue
			}
			print(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": l.RequestID, "response": map[string]any{"still_queued": []string{}}}})
			// Claude withdraws the approval that waits, as r1 may.
			print(map[string]any{"type": "control_cancel_request", "request_id": "r1"})
			result(true)
		case "control_response":
			switch l.Response.RequestID {
			case "r1":
				result(l.Response.Response.Behavior != "allow")
			case "r2":
				// The subagent's call runs, or is denied, and the subagent ends, which Claude tells of in a turn of its own.
				print(map[string]any{"type": "user", "parent_tool_use_id": "toolu_asker", "message": map[string]any{"role": "user", "content": []any{
					map[string]any{"type": "tool_result", "tool_use_id": "toolu_write", "content": l.Response.Response.Behavior, "is_error": l.Response.Response.Behavior != "allow"},
				}}})
				print(map[string]any{"type": "system", "subtype": "task_notification", "task_id": "a2", "tool_use_id": "toolu_asker", "status": "completed", "summary": "written"})
				reply("report")
				result(false)
			}
		case "user":
			echo(l)
			text := l.text()
			switch text {
			case "ask":
				print(map[string]any{"type": "control_request", "request_id": "r1", "request": map[string]any{
					"subtype": "can_use_tool", "tool_name": "Bash", "input": map[string]any{"command": "ls"},
				}})
			case "delegate":
				print(map[string]any{"type": "control_request", "request_id": "r1", "request": map[string]any{
					"subtype": "can_use_tool", "tool_name": "mcp__orchestrator__delegate", "input": map[string]any{"task": "fix it"},
				}})
			case "show":
				print(map[string]any{"type": "control_request", "request_id": "r1", "request": map[string]any{
					"subtype": "can_use_tool", "tool_name": "mcp__orchestrator__show", "input": map[string]any{"text": "done"},
				}})
			case "exit plan":
				print(map[string]any{"type": "control_request", "request_id": "r1", "request": map[string]any{
					"subtype": "can_use_tool", "tool_name": "ExitPlanMode", "input": map[string]any{"plan": "do it"},
				}})
			case "not orchestrator":
				print(map[string]any{"type": "control_request", "request_id": "r1", "request": map[string]any{
					"subtype": "can_use_tool", "tool_name": "mcp__orchestrator__delete_files", "input": map[string]any{},
				}})
			case "slow":
				reply("slow")
				held, interrupted := during(time.After(2 * time.Second))
				if interrupted {
					result(true)
					// Claude takes a moment to start the turn of the messages it holds, and an interrupt meanwhile
					// stops that turn before it takes them in.
					more, again := during(time.After(300 * time.Millisecond))
					if again {
						held = nil
					}
					ownTurn(append(held, more...))
					continue
				}
				for _, h := range held {
					echo(h)
				}
				result(false)
			case "late":
				reply("late")
				held, _ := during(time.After(300 * time.Millisecond))
				result(false)
				more, _ := during(time.After(time.Second))
				ownTurn(append(held, more...))
			case "subagent":
				// A subagent in the background: the turn ends on its call's launch, and its own lines come after.
				print(map[string]any{"type": "assistant", "uuid": "ucall", "message": map[string]any{"id": "msg_call", "role": "assistant", "content": []any{
					map[string]any{"type": "tool_use", "id": "toolu_agent", "name": "Agent", "input": map[string]any{"description": "List files", "prompt": "ls"}},
				}}})
				print(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "toolu_agent", "content": "Async agent launched"}}}})
				result(false)
				print(map[string]any{"type": "assistant", "uuid": "usub", "parent_tool_use_id": "toolu_agent", "message": map[string]any{"id": "msg_sub", "role": "assistant", "content": []any{
					map[string]any{"type": "text", "text": "a.go"},
				}}})
				print(map[string]any{"type": "system", "subtype": "task_notification", "task_id": "a1", "tool_use_id": "toolu_agent", "status": "completed", "summary": "a.go"})
			case "background":
				// A subagent and a shell in the background: the turn ends on their launch. The subagent's own shell ends
				// first, ORC_FAKE_TASK_WAIT in, then the subagent, whose end Claude tells of in a turn of its own a moment
				// later; Claude's shell runs until Claude exits.
				background := func(call, id, kind string, more map[string]any) {
					started := map[string]any{"type": "system", "subtype": "task_started", "task_id": id, "tool_use_id": call, "description": call, "is_backgrounded": true, "task_type": kind}
					maps.Copy(started, more)
					print(started)
				}
				notify := func(call string, more map[string]any) {
					ended := map[string]any{"type": "system", "subtype": "task_notification", "tool_use_id": call, "status": "completed", "summary": call + " done"}
					maps.Copy(ended, more)
					print(ended)
				}
				print(map[string]any{"type": "assistant", "uuid": "ucall", "message": map[string]any{"id": "msg_call", "role": "assistant", "content": []any{
					map[string]any{"type": "tool_use", "id": "toolu_bg", "name": "Agent", "input": map[string]any{"description": "List files", "prompt": "ls"}},
					map[string]any{"type": "tool_use", "id": "toolu_sh", "name": "Bash", "input": map[string]any{"command": "serve", "run_in_background": true}},
				}}})
				background("toolu_bg", "a1", "local_agent", nil)
				background("toolu_sh", "b1", chat.TaskShell, nil)
				print(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
					map[string]any{"type": "tool_result", "tool_use_id": "toolu_bg", "content": "Async agent launched"},
					map[string]any{"type": "tool_result", "tool_use_id": "toolu_sh", "content": "Command running in background"},
				}}})
				result(false)
				background("toolu_subsh", "b2", chat.TaskShell, map[string]any{"owned_by_subagent": true, "parent_task_id": "a1"})
				wait, err := time.ParseDuration(os.Getenv("ORC_FAKE_TASK_WAIT"))
				if err != nil {
					wait = 300 * time.Millisecond
				}
				during(time.After(wait))
				notify("toolu_subsh", map[string]any{"owned_by_subagent": true})
				print(map[string]any{"type": "assistant", "uuid": "usub", "parent_tool_use_id": "toolu_bg", "message": map[string]any{"id": "msg_sub", "role": "assistant", "content": []any{
					map[string]any{"type": "text", "text": "a.go"},
				}}})
				notify("toolu_bg", nil)
				if os.Getenv("ORC_FAKE_NO_REPORT") != "" {
					break
				}
				during(time.After(wait))
				reply("report")
				result(false)
			case "subagent asks":
				// A subagent in the background asks for an approval, naming its call and itself by its task id, as Claude
				// does, and the turn that started it ends while the approval waits.
				print(map[string]any{"type": "assistant", "uuid": "ucall", "message": map[string]any{"id": "msg_call", "role": "assistant", "content": []any{
					map[string]any{"type": "tool_use", "id": "toolu_asker", "name": "Agent", "input": map[string]any{"description": "Write sub.txt", "prompt": "write"}},
				}}})
				print(map[string]any{"type": "system", "subtype": "task_started", "task_id": "a2", "tool_use_id": "toolu_asker", "description": "Write sub.txt", "is_backgrounded": true, "task_type": "local_agent"})
				print(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "toolu_asker", "content": "Async agent launched"}}}})
				print(map[string]any{"type": "assistant", "uuid": "usub", "parent_tool_use_id": "toolu_asker", "message": map[string]any{"id": "msg_sub", "role": "assistant", "content": []any{
					map[string]any{"type": "tool_use", "id": "toolu_write", "name": "Write", "input": map[string]any{"file_path": "sub.txt", "content": "ok"}},
				}}})
				print(map[string]any{"type": "control_request", "request_id": "r2", "request": map[string]any{
					"subtype": "can_use_tool", "tool_name": "Write", "input": map[string]any{"file_path": "sub.txt", "content": "ok"}, "tool_use_id": "toolu_write", "agent_id": "a2",
				}})
				result(false)
			case "missed end":
				// A subagent that asks and whose end never comes: only Claude's list of its tasks says that it is gone.
				print(map[string]any{"type": "assistant", "uuid": "ucall", "message": map[string]any{"id": "msg_call", "role": "assistant", "content": []any{
					map[string]any{"type": "tool_use", "id": "toolu_lost", "name": "Agent", "input": map[string]any{"description": "Lost", "prompt": "ls"}},
				}}})
				print(map[string]any{"type": "system", "subtype": "background_tasks_changed", "tasks": []any{map[string]any{"task_id": "a3", "task_type": "local_agent"}}})
				print(map[string]any{"type": "system", "subtype": "task_started", "task_id": "a3", "tool_use_id": "toolu_lost", "description": "Lost", "is_backgrounded": true, "task_type": "local_agent"})
				print(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "toolu_lost", "content": "Async agent launched"}}}})
				print(map[string]any{"type": "control_request", "request_id": "r3", "request": map[string]any{
					"subtype": "can_use_tool", "tool_name": "Bash", "input": map[string]any{"command": "ls"}, "tool_use_id": "toolu_ls", "agent_id": "a3",
				}})
				result(false)
				during(time.After(300 * time.Millisecond))
				print(map[string]any{"type": "system", "subtype": "background_tasks_changed", "tasks": []any{}})
			case "big":
				reply(strings.Repeat("x", 1<<20))
				result(false)
			case "quit":
				os.Stdout.Close()
				time.Sleep(time.Second)
				os.Exit(0)
			case "crash":
				os.Exit(3)
			default:
				reply(text)
				result(false)
			}
		}
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type testHost struct {
	socket, log, stdin string
	echo               *syncBuffer
	cancel             context.CancelFunc
	done               chan error
}

// socketDir is under /tmp because t.TempDir() on macOS can push a socket path past its 104-byte limit.
func socketDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "orc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func startHost(t *testing.T, env ...string) *testHost {
	t.Helper()
	return startHostWith(t, nil, env...)
}

// startHostWith starts the host on the fake Claude with flags after its own.
func startHostWith(t *testing.T, flags []string, env ...string) *testHost {
	t.Helper()
	return startHostAt(t, "", flags, env...)
}

// startHostOn starts the host on the fake Claude with the chat log of an earlier run.
func startHostOn(t *testing.T, log string, env ...string) *testHost {
	t.Helper()
	return startHostAt(t, log, nil, env...)
}

// startHostAt starts the host on the fake Claude with flags after its own, keeping the chat log at log, a new one in a
// temp folder when it is "".
func startHostAt(t *testing.T, log string, flags []string, env ...string) *testHost {
	t.Helper()
	return startHostTuned(t, log, flags, nil, env...)
}

// shortTimeout is the host's wait for Claude's reply in the tests of a reply that comes too late, in place of the 10
// seconds, and shortGrace the time Claude has to exit after SIGTERM, in place of 5.
const (
	shortTimeout = 250 * time.Millisecond
	shortGrace   = 300 * time.Millisecond
)

// startHostTuned is startHostAt with tune changing the host's config before it runs, as a test sets the host's waits.
func startHostTuned(t *testing.T, log string, flags []string, tune func(*Config), env ...string) *testHost {
	t.Helper()
	dir := t.TempDir()
	h := &testHost{
		socket: filepath.Join(socketDir(t), "h.sock"),
		log:    cmp.Or(log, filepath.Join(dir, "chat.jsonl")),
		stdin:  filepath.Join(dir, "stdin.jsonl"),
		echo:   &syncBuffer{},
		done:   make(chan error, 1),
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	c := Config{
		Log:    h.log,
		Socket: h.socket,
		Dir:    dir,
		Agent:  claude.Provider{},
		Argv:   append([]string{os.Args[0], "-test.run=^TestHelperFakeClaude$", "--"}, flags...),
		Env:    append(os.Environ(), append([]string{"ORC_FAKE_CLAUDE=1", "ORC_FAKE_STDIN=" + h.stdin}, env...)...),
		Echo:   h.echo,
	}
	if tune != nil {
		tune(&c)
	}
	go func() { h.done <- Run(ctx, c) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-h.done:
		case <-time.After(10 * time.Second):
			t.Error("host did not stop")
		}
	})
	readyCtx, readyCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer readyCancel()
	if err := Ready(readyCtx, h.socket); err != nil {
		t.Fatal(err)
	}
	return h
}

func subscribe(t *testing.T, socket string, after int64) <-chan chat.Event {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan chat.Event, 4096)
	done := make(chan struct{})
	go func() {
		defer close(done)
		Subscribe(ctx, socket, after, func(e chat.Event) { ch <- e })
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return ch
}

func next(t *testing.T, ch <-chan chat.Event) chat.Event {
	t.Helper()
	select {
	case e := <-ch:
		return e
	case <-time.After(10 * time.Second):
		t.Fatal("no event within 10s")
		return chat.Event{}
	}
}

func waitKind(t *testing.T, ch <-chan chat.Event, kind chat.Kind) chat.Event {
	t.Helper()
	for {
		if e := next(t, ch); e.Kind == kind {
			return e
		}
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func stdinLines(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
}

func ctxT(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestSendReachesClaudeAndStreamsBack(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	if start := waitKind(t, events, chat.KindStart); start.Provider != "claude" || start.ProviderLabel != "Claude" {
		t.Errorf("the start names the agent %q, %q; want claude, Claude", start.Provider, start.ProviderLabel)
	}
	waitKind(t, events, chat.KindInit)

	if err := Send(ctxT(t), h.socket, "hi"); err != nil {
		t.Fatal(err)
	}
	var kinds []chat.Kind
	var message chat.Event
	for len(kinds) < 4 {
		e := next(t, events)
		kinds = append(kinds, e.Kind)
		if e.Kind == chat.KindMessage {
			message = e
		}
	}
	want := []chat.Kind{chat.KindUser, chat.KindDelta, chat.KindMessage, chat.KindTurnEnd}
	if fmt.Sprint(kinds) != fmt.Sprint(want) {
		t.Fatalf("kinds = %v, want %v", kinds, want)
	}
	if message.Text != "hi" {
		t.Fatalf("message = %q, want hi", message.Text)
	}
	eventually(t, "the echo of the reply", func() bool {
		echo := h.echo.String()
		return strings.Contains(echo, "you: hi") && strings.Contains(echo, "claude: hi")
	})
}

func TestClaudeThatDoesNotKnowTheThinkingFlagStartsWithoutIt(t *testing.T) {
	t.Parallel()
	h := startHostWith(t, []string{claude.ThinkingDisplay, "summarized"}, "ORC_FAKE_REJECT="+claude.ThinkingDisplay, "ORC_FAKE_REJECT_NAMES="+claude.ThinkingDisplay)
	events := subscribe(t, h.socket, 0)
	if err := Send(ctxT(t), h.socket, "hi"); err != nil {
		t.Fatal(err)
	}
	if e := waitKind(t, events, chat.KindMessage); e.Text != "hi" {
		t.Fatalf("message = %q, want hi", e.Text)
	}
	logged, err := chat.ReadLog(h.log, 0)
	if err != nil {
		t.Fatal(err)
	}
	var starts []string
	for _, e := range logged {
		switch e.Kind {
		case chat.KindStart:
			starts = append(starts, e.Text)
		case chat.KindExit:
			t.Errorf("logged the first start's exit: %+v", e)
		}
	}
	if !slices.Equal(starts, []string{"", claude.ThinkingDisplay}) {
		t.Errorf("starts = %q, want the run's, then one that names the flag left out", starts)
	}
	data, _ := os.ReadFile(h.stdin)
	if n := strings.Count(string(data), `"subtype":"initialize"`); n != 1 || strings.Count(string(data), `"type":"user"`) != 1 {
		t.Errorf("claude read %d initialize requests and the message %d times:\n%s", n, strings.Count(string(data), `"type":"user"`), data)
	}
	if !strings.Contains(h.echo.String(), "claude does not know "+claude.ThinkingDisplay) {
		t.Errorf("echo = %q", h.echo.String())
	}
}

func TestALargeReplayDoesNotBlockClaudesOutput(t *testing.T) {
	t.Parallel()
	h := startHostWith(t, []string{claude.ThinkingDisplay, "summarized"}, "ORC_FAKE_REJECT="+claude.ThinkingDisplay, "ORC_FAKE_REJECT_NAMES="+claude.ThinkingDisplay, "ORC_FAKE_REJECT_AFTER=500ms")
	events := subscribe(t, h.socket, 0)
	// The first claude reads none of it, so the host gives all of it to the second, which writes each message back
	// as it reads it: far more than a pipe holds, both ways.
	const n = 4
	errs := make(chan error, n)
	for i := range n {
		go func() { errs <- Send(ctxT(t), h.socket, fmt.Sprintf("message %d %s", i, strings.Repeat("y", 900<<10))) }()
	}
	for range n {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	waitKind(t, events, chat.KindTurnEnd)
	eventually(t, "every message on the second claude's stdin", func() bool {
		users := 0
		for _, l := range stdinLines(t, h.stdin) {
			if strings.HasPrefix(l, `{"type":"user"`) {
				users++
			}
		}
		return users == n
	})
}

// TestClaudesOutputIsReadWhileItsInputIsFull has Claude ask for a tool the host answers itself while a message fills its
// stdin, and read no more of it until its own output, more than a pipe holds, is read.
func TestClaudesOutputIsReadWhileItsInputIsFull(t *testing.T) {
	t.Parallel()
	const script = `
printf '%s\n' "$1"
read -r initialize
head -c 1 >/dev/null
printf '%s\n' "$2"
head -c 1048576 /dev/zero | tr '\0' ' '
echo
grep -q "$3" && echo '{"type":"result","subtype":"success"}'
`
	for name, tt := range map[string]struct {
		tool, answer string
		planOnly     bool
	}{
		"allows an orchestrator tool": {tool: "mcp__orchestrator__delegate", answer: `"behavior":"allow"`},
		"refuses to leave plan mode":  {tool: "ExitPlanMode", answer: `"behavior":"deny"`, planOnly: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ask := fmt.Sprintf(`{"type":"control_request","request_id":"r1","request":{"subtype":"can_use_tool","tool_name":%q,"input":{}}}`, tt.tool)
			h := startHostTuned(t, "", nil, func(c *Config) {
				c.Argv = []string{"/bin/sh", "-c", script, "sh", fakeInit, ask, tt.answer}
				c.PlanOnly = tt.planOnly
			})
			events := subscribe(t, h.socket, 0)
			waitKind(t, events, chat.KindInit)
			if err := Send(ctxT(t), h.socket, strings.Repeat("y", 900<<10)); err != nil {
				t.Fatal(err)
			}
			waitKind(t, events, chat.KindTurnEnd)
		})
	}
}

func TestAMessageAFailedStartNeverReadIsNotSent(t *testing.T) {
	t.Parallel()
	h := startHostWith(t, []string{claude.ThinkingDisplay, "summarized"}, "ORC_FAKE_REJECT="+claude.ThinkingDisplay, "ORC_FAKE_REJECT_NAMES=--model", "ORC_FAKE_REJECT_AFTER=500ms")
	if err := Send(ctxT(t), h.socket, "hi"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-h.done:
		h.done <- err
	case <-time.After(10 * time.Second):
		t.Fatal("the host did not end with claude")
	}
	logged, err := chat.ReadLog(h.log, 0)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []chat.Kind
	for _, e := range logged {
		kinds = append(kinds, e.Kind)
	}
	if want := []chat.Kind{chat.KindStart, chat.KindUser, chat.KindUnsent, chat.KindExit}; !slices.Equal(kinds, want) {
		t.Fatalf("log kinds = %v, want %v", kinds, want)
	}
	if user, unsent := logged[1], logged[2]; unsent.ID != user.ID || unsent.Text != "hi" || !unsent.Error {
		t.Errorf("unsent = %+v, want an error on the message %s", unsent, user.ID)
	}
}

func TestClaudeThatFailsOnAnotherFlagIsNotStartedAgain(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	c := Config{
		Log:    filepath.Join(dir, "chat.jsonl"),
		Socket: filepath.Join(socketDir(t), "h.sock"),
		Dir:    dir,
		Agent:  claude.Provider{},
		Argv:   []string{os.Args[0], "-test.run=^TestHelperFakeClaude$", "--", claude.ThinkingDisplay, "summarized"},
		Env:    append(os.Environ(), "ORC_FAKE_CLAUDE=1", "ORC_FAKE_REJECT="+claude.ThinkingDisplay, "ORC_FAKE_REJECT_NAMES=--model"),
		Echo:   &syncBuffer{},
	}
	if err := Run(ctxT(t), c); err == nil {
		t.Error("Run returned no error for a claude that failed")
	}
	logged, err := chat.ReadLog(c.Log, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(logged) != 2 || logged[0].Kind != chat.KindStart || logged[1].Kind != chat.KindExit || !logged[1].Error {
		t.Errorf("log = %+v, want the start and claude's failed exit", logged)
	}
}

func TestASubagentsEventsKeepTheirAgentCall(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)
	if err := Send(ctxT(t), h.socket, "subagent"); err != nil {
		t.Fatal(err)
	}
	streamed := waitKind(t, events, chat.KindMessage)
	end := waitKind(t, events, chat.KindTaskEnd)
	if streamed.Agent != "toolu_agent" || end.Parent != "toolu_agent" || end.Text != "a.go" || end.Error {
		t.Fatalf("streamed %+v and %+v", streamed, end)
	}
	got := logged(t, h.log, chat.KindToolUse, chat.KindMessage, chat.KindTaskEnd)
	if len(got) != 3 || got[0].Agent != "" || got[1].Agent != "toolu_agent" || got[2].Agent != "" {
		t.Fatalf("log = %+v, want the call, the subagent's message with its call, and its end", got)
	}
	eventually(t, "the echo of the subagent", func() bool {
		echo := h.echo.String()
		return strings.Contains(echo, "subagent: claude: a.go") && strings.Contains(echo, "task ended: a.go")
	})
}

// waitTask waits for the task start or end of call.
func waitTask(t *testing.T, ch <-chan chat.Event, kind chat.Kind, call string) chat.Event {
	t.Helper()
	for {
		if e := next(t, ch); e.Kind == kind && e.Parent == call {
			return e
		}
	}
}

func TestBackgroundTasksAreLoggedWithTheSubagentThatStartedThem(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)
	sendMessage(t, h.socket, "background")
	waitTask(t, events, chat.KindTaskEnd, "toolu_bg")
	waitKind(t, events, chat.KindTurnEnd)

	got := logged(t, h.log, chat.KindTaskStart, chat.KindTaskEnd)
	type task struct{ kind, call, agent, tool string }
	var tasks []task
	for _, e := range got {
		tasks = append(tasks, task{string(e.Kind), e.Parent, e.Agent, e.Tool})
	}
	want := []task{
		{"task_start", "toolu_bg", "", "local_agent"},
		{"task_start", "toolu_sh", "", chat.TaskShell},
		{"task_start", "toolu_subsh", "toolu_bg", chat.TaskShell},
		{"task_end", "toolu_subsh", "toolu_bg", ""},
		{"task_end", "toolu_bg", "", ""},
	}
	if !reflect.DeepEqual(tasks, want) {
		t.Fatalf("tasks logged %+v, want %+v", tasks, want)
	}
	eventually(t, "the echo of the tasks", func() bool {
		echo := h.echo.String()
		return strings.Contains(echo, "task started: toolu_bg") && strings.Contains(echo, "subagent: task started: toolu_subsh") && strings.Contains(echo, "task ended: toolu_bg done")
	})
}

func TestABackgroundSubagentKeepsTheHostBusyUntilClaudeHasToldOfItsEnd(t *testing.T) {
	t.Parallel()
	h := startHost(t, "ORC_FAKE_TASK_WAIT=1s")
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)
	hold := func() bool {
		t.Helper()
		idle, err := Hold(ctxT(t), h.socket)
		if err != nil {
			t.Fatal(err)
		}
		return idle
	}

	sendMessage(t, h.socket, "background")
	waitKind(t, events, chat.KindTurnEnd)
	if hold() {
		t.Error("held while a subagent works in the background")
	}
	err := SetMode(ctxT(t), h.socket, "plan")
	if refused := (*Refused)(nil); !errors.As(err, &refused) || refused.Reason != "Change access when the subagents end" {
		t.Errorf("mode change while a subagent works: %v", err)
	}
	waitTask(t, events, chat.KindTaskEnd, "toolu_bg")
	// Claude has not started the turn in which it tells of the end yet.
	if hold() {
		t.Error("held after the subagent's end, before Claude told of it")
	}
	if e := waitKind(t, events, chat.KindMessage); e.Text != "report" {
		t.Fatalf("message %+v, want Claude's report", e)
	}
	waitKind(t, events, chat.KindTurnEnd)
	// Only the shell runs now, which may be a server that never ends.
	if !hold() {
		t.Error("not held once only a shell runs")
	}
}

// tellsOfNoEnd is claude as an agent that starts no turn when a task of its own ends.
type tellsOfNoEnd struct{ claude.Provider }

func (tellsOfNoEnd) Capabilities() agent.Capabilities {
	return agent.Capabilities{FullNeedsRestart: true}
}

func TestTheHostEndsTheWorkOfAnAgentThatTellsOfNoSubagentsEnd(t *testing.T) {
	t.Parallel()
	h := startHostTuned(t, "", nil, func(c *Config) { c.Agent = tellsOfNoEnd{} }, "ORC_FAKE_NO_REPORT=1", "ORC_FAKE_TASK_WAIT=1s")
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)
	sendMessage(t, h.socket, "background")
	if e := waitKind(t, events, chat.KindTurnEnd); e.Quiet {
		t.Fatalf("the agent's own turn ended with %+v", e)
	}
	if idle, err := Hold(ctxT(t), h.socket); err != nil || idle {
		t.Errorf("hold while a subagent works = %v, %v, want busy", idle, err)
	}
	if e := waitTask(t, events, chat.KindTaskEnd, "toolu_bg"); !e.Quiet || e.Error || e.Stop != "" {
		t.Errorf("the subagent's end = %+v, want a quiet one that is no stop", e)
	}
	if e := next(t, events); e.Kind != chat.KindTurnEnd || !e.Quiet {
		t.Fatalf("after the last subagent came %+v, want the quiet end of the work", e)
	}
	// Only the shell runs now.
	if idle, err := Hold(ctxT(t), h.socket); err != nil || !idle {
		t.Errorf("hold after the subagent's end = %v, %v, want idle", idle, err)
	}
	eventually(t, "the echo of the end", func() bool { return strings.Contains(h.echo.String(), "subagents ended") })
}

func TestWhichEndOfATaskEndsTheWork(t *testing.T) {
	t.Parallel()
	start := func(call, kind string) chat.Event {
		return chat.Event{Kind: chat.KindTaskStart, Parent: call, Tool: kind}
	}
	end := func(call string) chat.Event { return chat.Event{Kind: chat.KindTaskEnd, Parent: call} }
	output, turnEnd := chat.Event{Kind: chat.KindMessage, Text: "hi"}, chat.Event{Kind: chat.KindTurnEnd}
	for _, tt := range []struct {
		name      string
		agent     agent.Connector
		events    []chat.Event
		turnEnds  int
		busyAfter bool
	}{
		{"the last subagent", tellsOfNoEnd{}, []chat.Event{output, start("a", chat.TaskAgent), start("b", chat.TaskAgent), turnEnd, end("a"), end("b")}, 2, false},
		{"one of two subagents", tellsOfNoEnd{}, []chat.Event{output, start("a", chat.TaskAgent), start("b", chat.TaskAgent), turnEnd, end("a")}, 1, true},
		{"a subagent in the turn that started it", tellsOfNoEnd{}, []chat.Event{output, start("a", chat.TaskAgent), end("a"), turnEnd}, 1, false},
		{"a subagent in a later turn", tellsOfNoEnd{}, []chat.Event{output, start("a", chat.TaskAgent), turnEnd, output, end("a")}, 1, true},
		{"a shell", tellsOfNoEnd{}, []chat.Event{output, start("s", chat.TaskShell), turnEnd, end("s")}, 1, false},
		{"a subagent of an agent that tells of it", claude.Provider{}, []chat.Event{output, start("a", chat.TaskAgent), turnEnd, end("a")}, 1, true},
		{"a shell of an agent that tells of it", claude.Provider{}, []chat.Event{output, start("s", chat.TaskShell), turnEnd, end("s")}, 1, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "chat.jsonl")
			log, err := chat.OpenLog(path)
			if err != nil {
				t.Fatal(err)
			}
			defer log.Close()
			h := &host{agent: tt.agent, log: log, echo: io.Discard, subagentCalls: map[string]string{}}
			for _, e := range tt.events {
				h.Event(e)
			}
			if got := len(logged(t, path, chat.KindTurnEnd)); got != tt.turnEnds {
				t.Errorf("%d turn ends logged, want %d", got, tt.turnEnds)
			}
			h.mu.Lock()
			defer h.mu.Unlock()
			if got := h.busyLocked(); got != tt.busyAfter {
				t.Errorf("busy = %v, want %v", got, tt.busyAfter)
			}
		})
	}
}

func TestASubagentsApprovalWaitsUntilItIsAnswered(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		answer func(t *testing.T, socket string)
		result string
	}{
		{"allowed", func(t *testing.T, socket string) {
			if err := Answer(ctxT(t), socket, "r2", true, ""); err != nil {
				t.Fatal(err)
			}
		}, "allow"},
		{"denied by a message", func(t *testing.T, socket string) { sendMessage(t, socket, "use b.txt") }, "deny"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := startHost(t)
			events := subscribe(t, h.socket, 0)
			waitKind(t, events, chat.KindInit)
			sendMessage(t, h.socket, "subagent asks")
			if asked := waitKind(t, events, chat.KindApproval); asked.Agent != "toolu_asker" || asked.Parent != "toolu_write" {
				t.Fatalf("approval %+v, want the subagent's for its Write", asked)
			}
			waitKind(t, events, chat.KindTurnEnd)
			if idle, err := Hold(ctxT(t), h.socket); err != nil || idle {
				t.Fatalf("hold while the subagent's approval waits: %v, %v", idle, err)
			}

			tt.answer(t, h.socket)
			if got := waitTask(t, events, chat.KindTaskEnd, "toolu_asker"); got.Kind != chat.KindTaskEnd {
				t.Fatal(got)
			}
			if e := waitKind(t, events, chat.KindMessage); e.Text != "report" {
				t.Fatalf("message %+v, want Claude's report", e)
			}
			waitKind(t, events, chat.KindTurnEnd)
			results := logged(t, h.log, chat.KindToolResult)
			if last := results[len(results)-1]; last.Parent != "toolu_write" || last.Text != tt.result {
				t.Errorf("the Write's result %+v, want %s", last, tt.result)
			}
			if users := logged(t, h.log, chat.KindUser); tt.result == "deny" && users[len(users)-1].Agent != "toolu_asker" {
				t.Errorf("the message that denied it %+v, want it to be the subagent's answer", users[len(users)-1])
			}
			if idle, err := Hold(ctxT(t), h.socket); err != nil || !idle {
				t.Errorf("hold once all ended: %v, %v", idle, err)
			}
		})
	}
}

func TestClaudesListOfItsTasksEndsATaskWhoseEndWasMissed(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)
	sendMessage(t, h.socket, "missed end")
	if asked := waitKind(t, events, chat.KindApproval); asked.Agent != "toolu_lost" {
		t.Fatalf("approval = %+v, want one from the subagent of toolu_lost", asked)
	}
	waitKind(t, events, chat.KindTurnEnd)
	if idle, err := Hold(ctxT(t), h.socket); err != nil || idle {
		t.Fatalf("hold while the subagent runs: %v, %v", idle, err)
	}
	for {
		if e := next(t, events); e.Kind == chat.KindTasks && string(e.Input) == "[]" {
			break
		}
	}
	if idle, err := Hold(ctxT(t), h.socket); err != nil || !idle {
		t.Errorf("hold once Claude lists no task, with the subagent's approval unanswered: %v, %v", idle, err)
	}
	if got := len(logged(t, h.log, chat.KindTasks)); got != 2 {
		t.Errorf("%d lists logged, want 2", got)
	}
}

func TestTasksOpenWhenClaudeExitsEndStopped(t *testing.T) {
	t.Parallel()
	h := startHost(t, "ORC_FAKE_TASK_WAIT=5s")
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)
	sendMessage(t, h.socket, "background")
	waitTask(t, events, chat.KindTaskStart, "toolu_subsh")
	h.cancel()
	waitKind(t, events, chat.KindExit)

	got := logged(t, h.log, chat.KindTaskEnd, chat.KindExit)
	type end struct {
		call, agent string
		stop        bool
	}
	var ends []end
	for _, e := range got[:len(got)-1] {
		ends = append(ends, end{e.Parent, e.Agent, e.Stop == chat.TaskStopped && e.Error})
	}
	want := []end{{"toolu_bg", "", true}, {"toolu_sh", "", true}, {"toolu_subsh", "toolu_bg", true}}
	if !reflect.DeepEqual(ends, want) || got[len(got)-1].Kind != chat.KindExit {
		t.Fatalf("ends %+v then %+v, want %+v then the exit", ends, got[len(got)-1], want)
	}
}

func TestEchoShowsAThoughtsFirstLine(t *testing.T) {
	if got := echoLine("claude", chat.Event{Kind: chat.KindThought, Text: "**Reading the router**\n\nIt holds the routes."}); got != "thinking: **Reading the router**" {
		t.Errorf("echo = %q", got)
	}
}

func TestApprovalRoundTrip(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	if err := Send(ctxT(t), h.socket, "ask"); err != nil {
		t.Fatal(err)
	}
	approval := waitKind(t, events, chat.KindApproval)
	if approval.ID != "r1" || approval.Tool != "Bash" {
		t.Fatalf("approval = %+v, want id r1 for Bash", approval)
	}
	if err := Answer(ctxT(t), h.socket, "r1", true, ""); err != nil {
		t.Fatal(err)
	}
	if e := waitKind(t, events, chat.KindAnswer); e.ID != "r1" || e.Text != "allow" {
		t.Fatalf("answer = %+v, want r1 allow", e)
	}
	if e := waitKind(t, events, chat.KindTurnEnd); e.Error {
		t.Fatal("turn ended with an error after allow")
	}
	var allow string
	for _, l := range stdinLines(t, h.stdin) {
		if strings.Contains(l, `"control_response"`) {
			allow = l
		}
	}
	if !strings.Contains(allow, `"behavior":"allow"`) || !strings.Contains(allow, `"updatedInput":{"command":"ls"}`) {
		t.Fatalf("control_response = %s, want allow with the tool's input", allow)
	}
	if err := Answer(ctxT(t), h.socket, "r1", true, ""); err == nil {
		t.Fatal("a second answer to r1 was accepted")
	}
}

func TestOrchestratorToolRunsWithoutAnApproval(t *testing.T) {
	t.Parallel()
	h := startHost(t, "ORC_FAKE_MODE=plan")
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	if err := Send(ctxT(t), h.socket, "delegate"); err != nil {
		t.Fatal(err)
	}
	if e := waitKind(t, events, chat.KindTurnEnd); e.Error {
		t.Fatal("turn ended with an error: the orchestrator tool was not allowed")
	}
	if got := modes(t, h.log); !slices.Equal(got, []string{"plan"}) {
		t.Fatalf("modes = %q, want the stand-in in plan mode", got)
	}
	if asked := logged(t, h.log, chat.KindApproval, chat.KindAnswer); len(asked) > 0 {
		t.Errorf("logged %+v, want no approval for the owner", asked)
	}
	var allow string
	for _, l := range stdinLines(t, h.stdin) {
		if strings.Contains(l, `"control_response"`) {
			allow = l
		}
	}
	if !strings.Contains(allow, `"request_id":"r1"`) || !strings.Contains(allow, `"behavior":"allow"`) || !strings.Contains(allow, `"updatedInput":{"task":"fix it"}`) {
		t.Fatalf("control_response = %s, want allow with the tool's input", allow)
	}
}

func TestPlanOnlyHostRefusesToLeavePlanMode(t *testing.T) {
	t.Parallel()
	h := startHostTuned(t, "", nil, func(c *Config) { c.PlanOnly = true }, "ORC_FAKE_MODE=plan")
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	if err := Send(ctxT(t), h.socket, "exit plan"); err != nil {
		t.Fatal(err)
	}
	if e := waitKind(t, events, chat.KindTurnEnd); !e.Error {
		t.Fatal("the turn ended as if Claude left plan mode")
	}
	if asked := logged(t, h.log, chat.KindApproval, chat.KindAnswer); len(asked) > 0 {
		t.Errorf("logged %+v, want no approval for the owner", asked)
	}
	var deny string
	for _, l := range stdinLines(t, h.stdin) {
		if strings.Contains(l, `"control_response"`) {
			deny = l
		}
	}
	want, _ := json.Marshal(prompts.PlanOnly("AskUserQuestion"))
	if !strings.Contains(deny, `"request_id":"r1"`) || !strings.Contains(deny, `"behavior":"deny"`) || !strings.Contains(deny, `"message":`+string(want)) {
		t.Fatalf("control_response = %s, want a deny with the plan-only reason", deny)
	}
	if err := SetMode(ctxT(t), h.socket, "default"); err == nil || !strings.HasSuffix(err.Error(), ": An orchestrator stays in plan mode") {
		t.Errorf("mode default: %v", err)
	}
	if got := modeRequests(t, h.stdin); len(got) != 0 {
		t.Errorf("stdin = %q, want no mode request", got)
	}
}

func TestExitPlanModeAsksTheOwner(t *testing.T) {
	t.Parallel()
	h := startHost(t, "ORC_FAKE_MODE=plan")
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	if err := Send(ctxT(t), h.socket, "exit plan"); err != nil {
		t.Fatal(err)
	}
	if e := waitKind(t, events, chat.KindApproval); e.Tool != "ExitPlanMode" {
		t.Fatalf("approval for %q, want the owner asked for ExitPlanMode", e.Tool)
	}
}

func TestOtherToolOfAServerNamedOrchestratorAsks(t *testing.T) {
	t.Parallel()
	h := startHost(t, "ORC_FAKE_MODE=plan")
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	if err := Send(ctxT(t), h.socket, "not orchestrator"); err != nil {
		t.Fatal(err)
	}
	if e := waitKind(t, events, chat.KindApproval); e.Tool != "mcp__orchestrator__delete_files" {
		t.Fatalf("approval for %q, want the owner asked for mcp__orchestrator__delete_files", e.Tool)
	}
	for _, l := range stdinLines(t, h.stdin) {
		if strings.Contains(l, `"control_response"`) {
			t.Fatalf("the host answered for the owner: %s", l)
		}
	}
}

func TestWriteToolOfAReadThreadAsksTheOwner(t *testing.T) {
	t.Parallel()
	for _, env := range [][]string{{"ORC_FAKE_MODE=plan"}, nil} {
		h := startHost(t, env...)
		events := subscribe(t, h.socket, 0)
		waitKind(t, events, chat.KindInit)

		if err := Send(ctxT(t), h.socket, "show"); err != nil {
			t.Fatal(err)
		}
		if e := waitKind(t, events, chat.KindApproval); e.Tool != "mcp__orchestrator__show" {
			t.Fatalf("%v: approval for %q, want the owner asked for mcp__orchestrator__show", env, e.Tool)
		}
		for _, l := range stdinLines(t, h.stdin) {
			if strings.Contains(l, `"control_response"`) {
				t.Fatalf("%v: the host answered for the owner: %s", env, l)
			}
		}
	}
}

func TestWriteToolRunsWithoutAnApprovalOnceTheModeWrites(t *testing.T) {
	t.Parallel()
	h := startHost(t, "ORC_FAKE_MODE=default")
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	if err := Send(ctxT(t), h.socket, "show"); err != nil {
		t.Fatal(err)
	}
	if e := waitKind(t, events, chat.KindTurnEnd); e.Error {
		t.Fatal("turn ended with an error: show was not allowed")
	}
	if asked := logged(t, h.log, chat.KindApproval, chat.KindAnswer); len(asked) > 0 {
		t.Errorf("logged %+v, want no approval for the owner", asked)
	}
}

func TestDenyEndsTheTurnWithAnError(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	if err := Send(ctxT(t), h.socket, "ask"); err != nil {
		t.Fatal(err)
	}
	waitKind(t, events, chat.KindApproval)
	if err := Answer(ctxT(t), h.socket, "r1", false, "not now"); err != nil {
		t.Fatal(err)
	}
	if e := waitKind(t, events, chat.KindAnswer); e.Text != "deny" || e.Body != "not now" {
		t.Fatalf("answer = %q for %q, want deny for the reason given", e.Text, e.Body)
	}
	if e := waitKind(t, events, chat.KindTurnEnd); !e.Error {
		t.Fatal("turn ended without an error after deny")
	}
	lines := stdinLines(t, h.stdin)
	if last := lines[len(lines)-1]; !strings.Contains(last, `"behavior":"deny"`) || !strings.Contains(last, `"message":"not now"`) {
		t.Fatalf("last stdin line = %s, want a deny with the message", last)
	}
}

func TestInterruptStopsTheTurn(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	if err := Send(ctxT(t), h.socket, "ask"); err != nil {
		t.Fatal(err)
	}
	waitKind(t, events, chat.KindApproval)
	if err := Interrupt(ctxT(t), h.socket); err != nil {
		t.Fatal(err)
	}
	if e := waitKind(t, events, chat.KindTurnEnd); !e.Error {
		t.Fatal("interrupted turn ended without an error")
	}
	var interrupts []string
	for _, l := range stdinLines(t, h.stdin) {
		if strings.Contains(l, `"subtype":"interrupt"`) {
			interrupts = append(interrupts, l)
		}
	}
	if len(interrupts) != 1 {
		t.Fatalf("%d interrupt requests on stdin, want 1", len(interrupts))
	}
	// As Esc in Claude's terminal, the interrupt stops the turn and leaves what runs in the background.
	if !strings.Contains(interrupts[0], `"spare_background_tasks":true`) {
		t.Errorf("interrupt %s does not spare the background tasks", interrupts[0])
	}
}

func TestConcurrentAnswersSendOne(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	if err := Send(ctxT(t), h.socket, "ask"); err != nil {
		t.Fatal(err)
	}
	waitKind(t, events, chat.KindApproval)
	const n = 10
	errs := make(chan error, n)
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() { errs <- Answer(ctxT(t), h.socket, "r1", true, "") })
	}
	wg.Wait()
	close(errs)
	accepted := 0
	for err := range errs {
		if err == nil {
			accepted++
		}
	}
	if accepted != 1 {
		t.Fatalf("%d answers accepted, want 1", accepted)
	}
	waitKind(t, events, chat.KindTurnEnd)
	logged, err := chat.ReadLog(h.log, 0)
	if err != nil {
		t.Fatal(err)
	}
	answers := 0
	for _, e := range logged {
		if e.Kind == chat.KindAnswer {
			answers++
		}
	}
	responses := 0
	for _, l := range stdinLines(t, h.stdin) {
		if strings.Contains(l, `"control_response"`) {
			responses++
		}
	}
	if answers != 1 || responses != 1 {
		t.Fatalf("%d answers logged and %d sent, want 1 each", answers, responses)
	}
}

func TestAnswerAfterTheTurnEndedIsRefused(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	if err := Send(ctxT(t), h.socket, "ask"); err != nil {
		t.Fatal(err)
	}
	waitKind(t, events, chat.KindApproval)
	if err := Interrupt(ctxT(t), h.socket); err != nil {
		t.Fatal(err)
	}
	waitKind(t, events, chat.KindTurnEnd)
	err := Answer(ctxT(t), h.socket, "r1", true, "")
	if err == nil || !strings.Contains(err.Error(), `no approval "r1" is waiting`) {
		t.Fatalf("late answer = %v, want no approval waiting", err)
	}
	logged, err := chat.ReadLog(h.log, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range logged {
		if e.Kind == chat.KindAnswer {
			t.Fatalf("a late answer was logged: %+v", e)
		}
	}
	for _, l := range stdinLines(t, h.stdin) {
		if strings.Contains(l, `"control_response"`) {
			t.Fatalf("a late answer reached claude: %s", l)
		}
	}
}

func TestDraftIsLoggedNotSent(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	if err := Draft(ctxT(t), h.socket, "later"); err != nil {
		t.Fatal(err)
	}
	if e := waitKind(t, events, chat.KindDraft); e.Text != "later" {
		t.Fatalf("draft = %q, want later", e.Text)
	}
	for _, l := range stdinLines(t, h.stdin) {
		if strings.Contains(l, "later") {
			t.Fatalf("draft reached claude: %s", l)
		}
	}
}

// seqs returns the Seqs of the persisted events among events.
func seqs(events []chat.Event) []int64 {
	var out []int64
	for _, e := range events {
		if e.Persisted() {
			out = append(out, e.Seq)
		}
	}
	return out
}

func checkRun(t *testing.T, got []int64, from int64) {
	t.Helper()
	for i, s := range got {
		if s != from+int64(i)+1 {
			t.Fatalf("seqs %v: want each seq once, in order, from %d", got, from+1)
		}
	}
}

func TestSubscribeReplaysThenGoesLive(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	first := subscribe(t, h.socket, 0)
	waitKind(t, first, chat.KindInit)

	if err := Send(ctxT(t), h.socket, "one"); err != nil {
		t.Fatal(err)
	}
	firstEnd := waitKind(t, first, chat.KindTurnEnd)
	if err := Send(ctxT(t), h.socket, "two"); err != nil {
		t.Fatal(err)
	}
	secondEnd := waitKind(t, first, chat.KindTurnEnd)

	later := subscribe(t, h.socket, firstEnd.Seq)
	var got []chat.Event
	for {
		e := next(t, later)
		got = append(got, e)
		if e.Seq == secondEnd.Seq {
			break
		}
	}
	want, err := chat.ReadLog(h.log, firstEnd.Seq)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("replay = %d events, want the second turn's %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Seq != want[i].Seq || got[i].Kind != want[i].Kind || got[i].Text != want[i].Text {
			t.Fatalf("replay[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}

	if err := Send(ctxT(t), h.socket, "three"); err != nil {
		t.Fatal(err)
	}
	var live []chat.Event
	for {
		e := next(t, later)
		live = append(live, e)
		if e.Kind == chat.KindTurnEnd {
			break
		}
	}
	if len(live) != 4 || live[1].Kind != chat.KindDelta || live[2].Text != "three" {
		t.Fatalf("live = %+v, want user, delta, message three, turn_end", live)
	}
	checkRun(t, seqs(append(got, live...)), firstEnd.Seq)
}

func TestSubscribeDuringTurnsHasNoGapsOrDoubles(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	const turns = 30
	sent := make(chan error, 1)
	go func() {
		for i := range turns {
			if err := Send(context.Background(), h.socket, fmt.Sprint("m", i)); err != nil {
				sent <- err
				return
			}
		}
		sent <- nil
	}()

	var subs []<-chan chat.Event
	for range 10 {
		subs = append(subs, subscribe(t, h.socket, 0))
		time.Sleep(5 * time.Millisecond)
	}
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	eventually(t, "all turns in the log", func() bool {
		events, _ := chat.ReadLog(h.log, 0)
		ends := 0
		for _, e := range events {
			if e.Kind == chat.KindTurnEnd {
				ends++
			}
		}
		return ends == turns
	})
	all, err := chat.ReadLog(h.log, 0)
	if err != nil {
		t.Fatal(err)
	}
	last := all[len(all)-1].Seq
	for i, ch := range subs {
		var got []chat.Event
		for {
			e := next(t, ch)
			got = append(got, e)
			if e.Seq == last {
				break
			}
		}
		t.Logf("subscriber %d: %d events", i, len(got))
		checkRun(t, seqs(got), 0)
	}
}

func TestSlowSubscriberIsDropped(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	fast := subscribe(t, h.socket, 0)
	waitKind(t, fast, chat.KindInit)

	slow, err := net.Dial("unix", h.socket)
	if err != nil {
		t.Fatal(err)
	}
	defer slow.Close()
	fmt.Fprintln(slow, `{"op":"subscribe","after":0}`)

	for range subscriberBuffer / 2 {
		if err := Send(ctxT(t), h.socket, "x"); err != nil {
			t.Fatal(err)
		}
	}
	if err := Send(ctxT(t), h.socket, "done"); err != nil {
		t.Fatal(err)
	}
	for {
		if e := waitKind(t, fast, chat.KindMessage); e.Text == "done" {
			break
		}
	}

	slow.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.Copy(io.Discard, slow); err != nil {
		t.Fatalf("slow subscriber was not dropped: %v", err)
	}
}

func TestSendAfterClaudeExitsFails(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	if err := Send(ctxT(t), h.socket, "quit"); err != nil {
		t.Fatal(err)
	}
	var refused string
	tries := 0
	eventually(t, "a send to be refused", func() bool {
		tries++
		text := fmt.Sprint("late ", tries)
		err := Send(ctxT(t), h.socket, text)
		if err != nil && strings.Contains(err.Error(), "claude has exited") {
			refused = text
			return true
		}
		return false
	})
	select {
	case <-h.done:
		h.done <- nil
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return after claude exited")
	}
	logged, err := chat.ReadLog(h.log, 0)
	if err != nil {
		t.Fatal(err)
	}
	if last := logged[len(logged)-1]; last.Kind != chat.KindExit {
		t.Fatalf("last event = %s, want exit", last.Kind)
	}
	for _, e := range logged {
		if e.Text == refused {
			t.Fatalf("a refused send was logged: %+v", e)
		}
	}
}

func TestBigLineIsNotCut(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	if err := Send(ctxT(t), h.socket, "big"); err != nil {
		t.Fatal(err)
	}
	if e := waitKind(t, events, chat.KindMessage); len(e.Text) != 1<<20 {
		t.Fatalf("message is %d bytes, want %d", len(e.Text), 1<<20)
	}
	logged, err := chat.ReadLog(h.log, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range logged {
		if e.Kind == chat.KindMessage && len(e.Text) != 1<<20 {
			t.Fatalf("logged message is %d bytes, want %d", len(e.Text), 1<<20)
		}
	}
}

func TestConcurrentSendsStayWholeLines(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	const n = 50
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := range n {
		wg.Go(func() {
			errs <- Send(ctxT(t), h.socket, fmt.Sprintf("message %d %s", i, strings.Repeat("y", 64<<10)))
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}

	users := func() int {
		count := 0
		for _, l := range stdinLines(t, h.stdin) {
			if strings.Contains(l, `"type":"user"`) {
				count++
			}
		}
		return count
	}
	eventually(t, "50 user lines on stdin", func() bool { return users() == n })
	eventually(t, "50 user events in the log", func() bool { return len(logged(t, h.log, chat.KindUser)) == n })
	var sent []string
	for i, l := range stdinLines(t, h.stdin) {
		var line struct {
			Type    string `json:"type"`
			Message struct {
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"message"`
		}
		if err := json.Unmarshal([]byte(l), &line); err != nil {
			t.Fatalf("stdin line %d is not valid JSON: %.80s", i, l)
		}
		if line.Type == "user" {
			sent = append(sent, line.Message.Content[0].Text)
		}
	}
	var inLog []string
	for _, e := range logged(t, h.log, chat.KindUser) {
		inLog = append(inLog, e.Text)
	}
	if len(inLog) != len(sent) {
		t.Fatalf("log has %d user events, stdin %d", len(inLog), len(sent))
	}
	for i := range sent {
		if inLog[i] != sent[i] {
			t.Fatalf("user message %d: log has %.12q, stdin %.12q; want the same order", i, inLog[i], sent[i])
		}
	}
}

func TestOversizedRequestIsRefused(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	conn, err := net.Dial("unix", h.socket)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	go fmt.Fprintf(conn, `{"op":"draft","text":"%s"}`+"\n", strings.Repeat("x", 2<<20))

	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		t.Fatalf("no reply to an oversized request: %v", err)
	}
	var rep reply
	if err := json.Unmarshal(line, &rep); err != nil {
		t.Fatal(err)
	}
	if rep.OK || !strings.Contains(rep.Error, "over 1 MB") {
		t.Fatalf("reply = %+v, want an error about the size", rep)
	}
	logged, err := chat.ReadLog(h.log, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range logged {
		if e.Kind == chat.KindDraft {
			t.Fatal("an oversized draft was logged")
		}
	}
}

func TestLongSocketPathFails(t *testing.T) {
	t.Parallel()
	dir := socketDir(t)
	socket := filepath.Join(dir, strings.Repeat("s", 120-len(dir)-1))
	if len(socket) != 120 {
		t.Fatalf("socket path is %d bytes, want 120", len(socket))
	}
	err := Run(context.Background(), Config{
		Agent:  claude.Provider{},
		Log:    filepath.Join(t.TempDir(), "chat.jsonl"),
		Socket: socket,
		Argv:   []string{os.Args[0], "-test.run=^TestHelperFakeClaude$"},
	})
	if err == nil || !strings.Contains(err.Error(), socket) {
		t.Fatalf("Run = %v, want an error naming %s", err, socket)
	}
}

func TestSecondHostOnASocketFails(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	err := Run(context.Background(), Config{
		Agent:  claude.Provider{},
		Log:    filepath.Join(t.TempDir(), "chat.jsonl"),
		Socket: h.socket,
		Argv:   []string{os.Args[0], "-test.run=^TestHelperFakeClaude$"},
	})
	if err == nil {
		t.Fatal("a second host started on a live socket")
	}
	if err := Send(ctxT(t), h.socket, "still there"); err != nil {
		t.Fatalf("first host stopped answering: %v", err)
	}
}

func TestStaleSocketIsReplaced(t *testing.T) {
	t.Parallel()
	socket := filepath.Join(socketDir(t), "h.sock")
	// A bound socket that never listened refuses connections, even while a test running in parallel forks with its fd open.
	fd, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Bind(fd, &syscall.SockaddrUnix{Name: socket}); err != nil {
		t.Fatal(err)
	}
	syscall.Close(fd)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	dir := t.TempDir()
	go func() {
		done <- Run(ctx, Config{
			Agent:  claude.Provider{},
			Log:    filepath.Join(dir, "chat.jsonl"),
			Socket: socket,
			Argv:   []string{os.Args[0], "-test.run=^TestHelperFakeClaude$"},
			Env:    append(os.Environ(), "ORC_FAKE_CLAUDE=1", "ORC_FAKE_STDIN="+filepath.Join(dir, "stdin.jsonl")),
		})
	}()
	defer func() {
		cancel()
		<-done
	}()
	if err := Ready(ctxT(t), socket); err != nil {
		t.Fatal(err)
	}
	eventually(t, "socket mode 600", func() bool {
		info, err := os.Stat(socket)
		return err == nil && info.Mode().Perm() == 0o600
	})
}

func TestCancelStopsClaude(t *testing.T) {
	t.Parallel()
	pidFile := filepath.Join(t.TempDir(), "grandchild.pid")
	h := startHostTuned(t, "", nil, func(c *Config) { c.StopGrace = shortGrace }, "ORC_FAKE_IGNORE_TERM=1", "ORC_FAKE_GRANDCHILD="+pidFile)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)
	var grandchild int
	eventually(t, "the grandchild's pid", func() bool {
		raw, _ := os.ReadFile(pidFile)
		_, err := fmt.Sscan(string(raw), &grandchild)
		return err == nil
	})
	t.Cleanup(func() { syscall.Kill(grandchild, syscall.SIGKILL) })

	start := time.Now()
	h.cancel()
	select {
	case <-h.done:
		h.done <- nil
	case <-time.After(8 * time.Second):
		t.Fatal("Run did not return within 8s of cancel, though the host's grace is under a second")
	}
	t.Logf("Run returned %s after cancel", time.Since(start).Round(time.Millisecond))
	logged, err := chat.ReadLog(h.log, 0)
	if err != nil {
		t.Fatal(err)
	}
	if last := logged[len(logged)-1]; last.Kind != chat.KindExit {
		t.Fatalf("last event = %s, want exit", last.Kind)
	}
	if _, err := os.Stat(h.socket); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("socket left behind: %v", err)
	}
	eventually(t, "claude's grandchild to be killed", func() bool {
		return errors.Is(syscall.Kill(grandchild, 0), syscall.ESRCH)
	})
}

func TestSocketFolderWiderThan0700Fails(t *testing.T) {
	t.Parallel()
	for _, mode := range []os.FileMode{0o755, 0o750, 0o770} {
		dir := socketDir(t)
		if err := os.Chmod(dir, mode); err != nil {
			t.Fatal(err)
		}
		socket := filepath.Join(dir, "s")
		err := Run(context.Background(), Config{
			Agent:  claude.Provider{},
			Log:    filepath.Join(t.TempDir(), "chat.jsonl"),
			Socket: socket,
			Argv:   []string{os.Args[0], "-test.run=^TestHelperFakeClaude$"},
		})
		if err == nil || !strings.Contains(err.Error(), dir) {
			t.Fatalf("mode %o: Run = %v, want an error naming %s", mode, err, dir)
		}
		if _, statErr := os.Lstat(socket); statErr == nil {
			t.Fatalf("mode %o: a socket was made in the folder", mode)
		}
	}
}

func TestEchoShowsEachTurnsOwnCostAndANewSessionOnce(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	h := &host{agent: claude.Provider{}, echo: &out}
	for _, e := range []chat.Event{
		{Kind: chat.KindInit, ID: "s1"},
		{Kind: chat.KindTurnEnd, Cost: 0.0061},
		{Kind: chat.KindInit, ID: "s1"},
		{Kind: chat.KindTurnEnd, Cost: 0.0091},
		{Kind: chat.KindInit, ID: "s2"},
		{Kind: chat.KindTurnEnd, Cost: 0.0104, Error: true},
		{Kind: chat.KindTurnEnd},
		{Kind: chat.KindTurnEnd, Cost: 0.0111},
		{Kind: chat.KindTurnEnd, Cost: 0.002},
	} {
		h.echoEvent(e)
	}
	want := "session s1\nturn ended, $0.0061\nturn ended, $0.0030\nsession s2\nturn ended, $0.0013, with an error\nturn ended\nturn ended, $0.0007\nturn ended, $0.0020\n"
	if got := out.String(); got != want {
		t.Errorf("echo =\n%s\nwant\n%s", got, want)
	}
}

// logged returns the logged events of the given kinds, all of them when none are given.
func logged(t *testing.T, path string, kinds ...chat.Kind) []chat.Event {
	t.Helper()
	all, err := chat.ReadLog(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []chat.Event
	for _, e := range all {
		if len(kinds) == 0 || slices.Contains(kinds, e.Kind) {
			out = append(out, e)
		}
	}
	return out
}

// userLines returns claude's stdin user lines.
func userLines(t *testing.T, path string) []fakeLine {
	t.Helper()
	var out []fakeLine
	for _, raw := range stdinLines(t, path) {
		var l fakeLine
		if json.Unmarshal([]byte(raw), &l) == nil && l.Type == "user" {
			out = append(out, l)
		}
	}
	return out
}

func sendMessage(t *testing.T, socket, text string, files ...string) string {
	t.Helper()
	id, err := SendMessage(ctxT(t), socket, Message{Text: text, Files: files})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// index is the position of the first event with kind and id, -1 for none.
func index(events []chat.Event, kind chat.Kind, id string) int {
	return slices.IndexFunc(events, func(e chat.Event) bool { return e.Kind == kind && e.ID == id })
}

func TestSendReturnsTheMessageID(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	id := sendMessage(t, h.socket, "hi")
	if id == "" {
		t.Fatal("send replied with no id")
	}
	if e := waitKind(t, events, chat.KindUser); e.ID != id || e.Text != "hi" {
		t.Fatalf("user event = %+v, want id %s", e, id)
	}
	waitKind(t, events, chat.KindTurnEnd)
	lines := userLines(t, h.stdin)
	if len(lines) != 1 || lines[0].UUID != id {
		t.Fatalf("stdin user lines = %+v, want one with uuid %s", lines, id)
	}
	if got := len(logged(t, h.log, chat.KindUser, chat.KindQueued)); got != 1 {
		t.Fatalf("%d user and queued events, want 1: the echo is not logged again", got)
	}
}

func TestSendWhileBusyIsQueuedThenDelivered(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	sendMessage(t, h.socket, "slow")
	waitKind(t, events, chat.KindMessage)
	nextID := sendMessage(t, h.socket, "next")
	waitKind(t, events, chat.KindTurnEnd)

	log := logged(t, h.log)
	queued, end, user := index(log, chat.KindQueued, nextID), index(log, chat.KindTurnEnd, ""), index(log, chat.KindUser, nextID)
	if queued < 0 || queued > end || user < queued {
		t.Fatalf("log = %+v, want queued{next} before the first turn_end, then user{next}", log)
	}
	if log[user].Text != "next" {
		t.Fatalf("user event = %+v, want the queued text", log[user])
	}
	count := 0
	for _, l := range userLines(t, h.stdin) {
		if l.text() == "next" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("stdin holds next %d times, want once", count)
	}

	after := sendMessage(t, h.socket, "after")
	if e := waitKind(t, events, chat.KindUser); e.ID != after {
		t.Fatalf("event = %+v, want the message after the turn logged as the user's at once", e)
	}
}

func TestMessageAfterTheLastStepWaitsForItsOwnTurn(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	sendMessage(t, h.socket, "late")
	waitKind(t, events, chat.KindMessage)
	first := sendMessage(t, h.socket, "one")
	if e := waitKind(t, events, chat.KindQueued); e.ID != first {
		t.Fatalf("queued = %+v, want %s", e, first)
	}
	waitKind(t, events, chat.KindTurnEnd)
	second := sendMessage(t, h.socket, "two")
	if e := next(t, events); e.Kind != chat.KindQueued || e.ID != second {
		t.Fatalf("event = %+v, want %s queued: a written message keeps the host busy after the turn ends", e, second)
	}
	waitKind(t, events, chat.KindTurnEnd)
	log := logged(t, h.log)
	if index(log, chat.KindUser, first) < 0 || index(log, chat.KindUser, second) < 0 {
		t.Fatalf("log = %+v, want both messages logged as the user's at their echo", log)
	}
}

func TestSendNowInterruptsAndDeliversFirst(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	sendMessage(t, h.socket, "slow")
	waitKind(t, events, chat.KindMessage)
	first := sendMessage(t, h.socket, "first")
	second := sendMessage(t, h.socket, "second")
	if err := SendNow(ctxT(t), h.socket, "not-queued"); err == nil || !strings.Contains(err.Error(), "no queued message not-queued") {
		t.Fatalf("SendNow(unknown) = %v, want no queued message", err)
	}
	if err := SendNow(ctxT(t), h.socket, second); err != nil {
		t.Fatal(err)
	}
	if e := waitKind(t, events, chat.KindInterrupt); e.ID != second {
		t.Fatalf("interrupt = %+v, want it to name %s", e, second)
	}
	if e := waitKind(t, events, chat.KindTurnEnd); !e.Error {
		t.Fatal("interrupted turn ended without an error")
	}
	waitKind(t, events, chat.KindTurnEnd)

	log := logged(t, h.log)
	interrupt := index(log, chat.KindInterrupt, second)
	if index(log, chat.KindUser, first) < interrupt || index(log, chat.KindUser, second) < interrupt {
		t.Fatalf("log = %+v, want both messages logged as the user's after the interrupt", log)
	}
	var texts []string
	for _, l := range userLines(t, h.stdin) {
		texts = append(texts, l.text())
	}
	if fmt.Sprint(texts) != "[slow first second]" {
		t.Fatalf("stdin user lines = %v, want each message once: Claude runs the queued ones after the interrupt", texts)
	}
	interrupts := 0
	for _, l := range stdinLines(t, h.stdin) {
		if strings.Contains(l, `"subtype":"interrupt"`) {
			interrupts++
		}
	}
	if interrupts != 1 {
		t.Fatalf("%d interrupts on stdin, want 1", interrupts)
	}
	if err := SendNow(ctxT(t), h.socket, second); err == nil {
		t.Fatal("SendNow of a delivered message was accepted")
	}
}

func TestSendNowAfterTheTurnEndedKeepsTheMessage(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	sendMessage(t, h.socket, "slow")
	waitKind(t, events, chat.KindMessage)
	queued := sendMessage(t, h.socket, "next")
	if err := SendNow(ctxT(t), h.socket, queued); err != nil {
		t.Fatal(err)
	}
	waitKind(t, events, chat.KindTurnEnd)
	if err := SendNow(ctxT(t), h.socket, queued); err != nil {
		t.Fatalf("SendNow while Claude starts the queued message's turn = %v, want nil", err)
	}
	eventually(t, "the queued message taken in", func() bool { return index(logged(t, h.log), chat.KindUser, queued) >= 0 })
	log := logged(t, h.log)
	if index(log, chat.KindUnsent, queued) >= 0 {
		t.Fatalf("log = %+v, want %s not logged unsent", log, queued)
	}
	interrupts := 0
	for _, e := range log {
		if e.Kind == chat.KindInterrupt {
			interrupts++
		}
	}
	if interrupts != 1 {
		t.Fatalf("%d interrupts logged, want 1: the turn had ended, so Claude runs the message by itself", interrupts)
	}
}

func TestSendKeepsWhoItIsFrom(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	from := func(text, thread string) string {
		t.Helper()
		id, err := SendMessage(ctxT(t), h.socket, Message{Text: text, From: thread})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	idle := from("hi", "main/aaaaaaaa")
	waitKind(t, events, chat.KindTurnEnd)
	owner := from("slow", "")
	waitKind(t, events, chat.KindMessage)
	busy := from("next", "main/bbbbbbbb")
	if err := InterruptFrom(ctxT(t), h.socket, "main/cccccccc"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the queued message taken in", func() bool { return index(logged(t, h.log), chat.KindUser, busy) >= 0 })
	waitKind(t, events, chat.KindTurnEnd) // the interrupted turn
	waitKind(t, events, chat.KindTurnEnd) // the queued message's own turn
	from("slow", "")
	waitKind(t, events, chat.KindMessage)
	steered := from("now", "main/dddddddd")
	if err := SendNowFrom(ctxT(t), h.socket, steered, "main/dddddddd"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the steered message taken in", func() bool { return index(logged(t, h.log), chat.KindUser, steered) >= 0 })

	tests := []struct {
		name string
		kind chat.Kind
		id   string
		want string
	}{
		{"a message to an idle Claude", chat.KindUser, idle, "main/aaaaaaaa"},
		{"the owner's message", chat.KindUser, owner, ""},
		{"a message queued during a turn", chat.KindQueued, busy, "main/bbbbbbbb"},
		{"the queued message once taken in", chat.KindUser, busy, "main/bbbbbbbb"},
		{"an interrupt a thread asked for", chat.KindInterrupt, "", "main/cccccccc"},
		{"a send now a thread asked for", chat.KindInterrupt, steered, "main/dddddddd"},
	}
	log := logged(t, h.log)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			i := index(log, tt.kind, tt.id)
			if i < 0 {
				t.Fatalf("no %s event %s in %+v", tt.kind, tt.id, log)
			}
			if log[i].From != tt.want {
				t.Errorf("%s event from %q, want %q", tt.kind, log[i].From, tt.want)
			}
		})
	}
}

func TestSendKeepsTheBodyAndTheResultMark(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	send := func(m Message) string {
		t.Helper()
		id, err := SendMessage(ctxT(t), h.socket, m)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	result := send(Message{Text: "APPLICATION_PROMPT: Task done:\n\nfound it", From: "main/aaaaaaaa", Body: "found it", Result: true})
	waitKind(t, events, chat.KindTurnEnd)
	send(Message{Text: "slow"})
	waitKind(t, events, chat.KindMessage)
	queued := send(Message{Text: "APPLICATION_PROMPT: check the tests", From: "main/bbbbbbbb", Body: "check the tests"})
	if err := Interrupt(ctxT(t), h.socket); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the queued message taken in", func() bool { return index(logged(t, h.log), chat.KindUser, queued) >= 0 })

	log := logged(t, h.log)
	for _, tt := range []struct {
		name   string
		kind   chat.Kind
		id     string
		body   string
		result bool
	}{
		{"a result to an idle Claude", chat.KindUser, result, "found it", true},
		{"a message queued during a turn", chat.KindQueued, queued, "check the tests", false},
		{"the queued message once taken in", chat.KindUser, queued, "check the tests", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			i := index(log, tt.kind, tt.id)
			if i < 0 {
				t.Fatalf("no %s event %s in %+v", tt.kind, tt.id, log)
			}
			if log[i].Body != tt.body || log[i].Result != tt.result {
				t.Errorf("%s event has body %q and result %v, want %q and %v", tt.kind, log[i].Body, log[i].Result, tt.body, tt.result)
			}
		})
	}
	if i := index(log, chat.KindUser, result); log[i].Text != "APPLICATION_PROMPT: Task done:\n\nfound it" {
		t.Errorf("the result's text is %q, want the framed text Claude got", log[i].Text)
	}
}

func TestUnsentKeepsTheBody(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	sendMessage(t, h.socket, "slow")
	waitKind(t, events, chat.KindMessage)
	lost, err := SendMessage(ctxT(t), h.socket, Message{Text: "lost", From: "main/bbbbbbbb", Body: "the bare words"})
	if err != nil {
		t.Fatal(err)
	}
	if err := Interrupt(ctxT(t), h.socket); err != nil {
		t.Fatal(err)
	}
	if e := waitKind(t, events, chat.KindUnsent); e.ID != lost || e.Body != "the bare words" || e.From != "main/bbbbbbbb" {
		t.Errorf("unsent = %+v, want the message's bare words and sender", e)
	}
}

func TestAMessageAFailedStartNeverReadKeepsItsBody(t *testing.T) {
	t.Parallel()
	h := startHostWith(t, []string{claude.ThinkingDisplay, "summarized"}, "ORC_FAKE_REJECT="+claude.ThinkingDisplay, "ORC_FAKE_REJECT_NAMES=--model", "ORC_FAKE_REJECT_AFTER=500ms")
	if _, err := SendMessage(ctxT(t), h.socket, Message{Text: "APPLICATION_PROMPT: hi", From: "main/aaaaaaaa", Body: "hi"}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-h.done:
		h.done <- err
	case <-time.After(10 * time.Second):
		t.Fatal("the host did not end with claude")
	}
	logged, err := chat.ReadLog(h.log, 0)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(logged, func(e chat.Event) bool { return e.Kind == chat.KindUnsent })
	if i < 0 {
		t.Fatalf("no unsent event in %+v", logged)
	}
	if e := logged[i]; e.Body != "hi" || e.From != "main/aaaaaaaa" || !e.Error {
		t.Errorf("unsent = %+v, want the bare words, the sender and an error", e)
	}
}

func TestAThreadsMessageNeverAnswersAnApproval(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	sendMessage(t, h.socket, "ask")
	waitKind(t, events, chat.KindApproval)
	before := len(stdinLines(t, h.stdin))
	_, err := SendMessage(ctxT(t), h.socket, Message{Text: "yes, go on", From: "main/aaaaaaaa"})
	if !errors.Is(err, ErrApprovalWaits) {
		t.Fatalf("a thread's send during an approval = %v, want ErrApprovalWaits", err)
	}
	if got := logged(t, h.log, chat.KindAnswer, chat.KindUser, chat.KindQueued); len(got) != 1 {
		t.Fatalf("logged %+v, want only the first message: no answer and no message", got)
	}
	if got := len(stdinLines(t, h.stdin)); got != before {
		t.Fatalf("stdin has %d lines, want %d: nothing written", got, before)
	}
	if err := Answer(ctxT(t), h.socket, "r1", true, ""); err != nil {
		t.Fatal(err)
	}
	waitKind(t, events, chat.KindTurnEnd)
	if _, err := SendMessage(ctxT(t), h.socket, Message{Text: "now", From: "main/aaaaaaaa"}); err != nil {
		t.Fatalf("a thread's send once the approval is answered = %v", err)
	}
}

func TestSendDuringApprovalDeniesWithTheText(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	sendMessage(t, h.socket, "ask")
	waitKind(t, events, chat.KindApproval)
	id := sendMessage(t, h.socket, "use ls instead")
	if e := waitKind(t, events, chat.KindAnswer); e.ID != "r1" || e.Text != "deny" {
		t.Fatalf("answer = %+v, want r1 deny", e)
	}
	if e := next(t, events); e.Kind != chat.KindUser || e.ID != id || e.Parent != "r1" || e.Text != "use ls instead" {
		t.Fatalf("event = %+v, want the user's message with parent r1", e)
	}
	waitKind(t, events, chat.KindTurnEnd)

	if got := denyReason(t, h.stdin); got != prompts.Denied("use ls instead", nil) {
		t.Fatalf("deny reason = %q, want the text in its framing", got)
	}
	if lines := userLines(t, h.stdin); len(lines) != 1 {
		t.Fatalf("%d user lines on stdin, want only the first", len(lines))
	}
}

func TestSendWithImagesDuringApprovalDeniesWithTheirPaths(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	sendMessage(t, h.socket, "ask")
	waitKind(t, events, chat.KindApproval)
	png := writePNG(t)
	id := sendMessage(t, h.socket, "", png)
	if e := waitKind(t, events, chat.KindAnswer); e.ID != "r1" || e.Text != "deny" {
		t.Fatalf("answer = %+v, want r1 deny", e)
	}
	if e := next(t, events); e.Kind != chat.KindUser || e.ID != id || e.Parent != "r1" || !slices.Equal(e.Files, []string{png}) {
		t.Fatalf("event = %+v, want the user's message with parent r1 and its image", e)
	}
	waitKind(t, events, chat.KindTurnEnd)

	if got := denyReason(t, h.stdin); got != prompts.Denied("", []string{png}) || !strings.Contains(got, png) {
		t.Fatalf("deny reason = %q, want one that names %s", got, png)
	}
	if lines := userLines(t, h.stdin); len(lines) != 1 {
		t.Fatalf("%d user lines on stdin, want only the first", len(lines))
	}
}

// denyReason is the reason of the last deny written to Claude's stdin.
func denyReason(t *testing.T, stdin string) string {
	t.Helper()
	var deny string
	for _, l := range stdinLines(t, stdin) {
		if strings.Contains(l, `"control_response"`) {
			deny = l
		}
	}
	var answer struct {
		Response struct {
			Response struct {
				Behavior string `json:"behavior"`
				Message  string `json:"message"`
			} `json:"response"`
		} `json:"response"`
	}
	if err := json.Unmarshal([]byte(deny), &answer); err != nil {
		t.Fatal(err)
	}
	if r := answer.Response.Response; r.Behavior != "deny" {
		t.Fatalf("control_response = %s, want a deny", deny)
	}
	return answer.Response.Response.Message
}

func TestAnswerWithInputAllowsWithTheGivenInput(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	sendMessage(t, h.socket, "ask")
	waitKind(t, events, chat.KindApproval)
	if err := AnswerWith(ctxT(t), h.socket, "r1", json.RawMessage(`["not an object"]`)); err == nil {
		t.Fatal("an input that is not an object was accepted")
	}
	given := `{"command":"ls -la","answers":{"Which?":"Red"}}`
	if err := AnswerWith(ctxT(t), h.socket, "r1", json.RawMessage(given)); err != nil {
		t.Fatal(err)
	}
	if e := waitKind(t, events, chat.KindAnswer); string(e.Input) != given {
		t.Fatalf("logged answer input = %s, want %s", e.Input, given)
	}
	if e := waitKind(t, events, chat.KindTurnEnd); e.Error {
		t.Fatal("turn ended with an error after allow")
	}
	for _, l := range stdinLines(t, h.stdin) {
		if !strings.Contains(l, `"control_response"`) {
			continue
		}
		var answer struct {
			Response struct {
				Response struct {
					Behavior     string          `json:"behavior"`
					UpdatedInput json.RawMessage `json:"updatedInput"`
				} `json:"response"`
			} `json:"response"`
		}
		if err := json.Unmarshal([]byte(l), &answer); err != nil {
			t.Fatal(err)
		}
		if r := answer.Response.Response; r.Behavior != "allow" || string(r.UpdatedInput) != given {
			t.Fatalf("answer = %s, want allow with %s", l, given)
		}
		return
	}
	t.Fatal("no control_response on stdin")
}

func TestDenyLogsNoInput(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	sendMessage(t, h.socket, "ask")
	waitKind(t, events, chat.KindApproval)
	if _, err := call(ctxT(t), h.socket, request{Op: opAnswer, ID: "r1", Input: json.RawMessage(`{"answers":{"Which?":"Red"}}`)}); err != nil {
		t.Fatal(err)
	}
	if e := waitKind(t, events, chat.KindAnswer); e.Text != "deny" || e.Input != nil {
		t.Fatalf("logged answer = %+v, want a deny with no input", e)
	}
}

func TestInterruptIsLogged(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	sendMessage(t, h.socket, "slow")
	waitKind(t, events, chat.KindMessage)
	if err := Interrupt(ctxT(t), h.socket); err != nil {
		t.Fatal(err)
	}
	if e := next(t, events); e.Kind != chat.KindInterrupt || e.ID != "" {
		t.Fatalf("event = %+v, want an interrupt", e)
	}
	waitKind(t, events, chat.KindTurnEnd)
	eventually(t, "the interrupt in the pane", func() bool { return strings.Contains(h.echo.String(), "interrupted") })
}

// writePNG writes a 1x1 png and returns its path.
func writePNG(t *testing.T) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "dot.png")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSendWithImagesBuildsImageBlocks(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	path := writePNG(t)
	id := sendMessage(t, h.socket, "what is this", path)
	if e := waitKind(t, events, chat.KindUser); e.ID != id || len(e.Files) != 1 || e.Files[0] != path {
		t.Fatalf("user event = %+v, want files [%s]", e, path)
	}
	waitKind(t, events, chat.KindTurnEnd)
	var line struct {
		Message struct {
			Content []struct {
				Type   string `json:"type"`
				Text   string `json:"text"`
				Source struct {
					Type      string `json:"type"`
					MediaType string `json:"media_type"`
					Data      string `json:"data"`
				} `json:"source"`
			} `json:"content"`
		} `json:"message"`
	}
	for _, l := range stdinLines(t, h.stdin) {
		if strings.Contains(l, `"type":"user"`) {
			if err := json.Unmarshal([]byte(l), &line); err != nil {
				t.Fatal(err)
			}
		}
	}
	content := line.Message.Content
	if len(content) != 2 || content[0].Type != "image" || content[0].Source.MediaType != "image/png" || content[1].Text != "what is this" {
		t.Fatalf("content = %+v, want a png image block, then the text", content)
	}
	if content[0].Source.Type != "base64" || content[0].Source.Data != base64.StdEncoding.EncodeToString(readFile(t, path)) {
		t.Fatalf("image source = %+v, want the file in base64", content[0].Source)
	}
}

func TestImageOverTheLimitIsRefused(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	dir := t.TempDir()
	dot := readFile(t, writePNG(t))
	big := filepath.Join(dir, "big.png")
	if err := os.WriteFile(big, append(dot, make([]byte, MaxImage+1-len(dot))...), 0o600); err != nil {
		t.Fatal(err)
	}
	most := filepath.Join(dir, "most.png")
	if err := os.WriteFile(most, append(dot, make([]byte, MaxImage-len(dot))...), 0o600); err != nil {
		t.Fatal(err)
	}
	text := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(text, []byte("plain words"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := logged(t, h.log)
	for _, path := range []string{big, text, filepath.Join(dir, "missing.png")} {
		_, err := SendMessage(ctxT(t), h.socket, Message{Text: "see", Files: []string{path}})
		if err == nil || !strings.Contains(err.Error(), path) {
			t.Fatalf("send of %s = %v, want an error naming it", path, err)
		}
	}
	if _, err := SendMessage(ctxT(t), h.socket, Message{Text: "see", Files: []string{big}}); err == nil || !strings.Contains(err.Error(), "is over 3.75 MB") {
		t.Fatalf("send of a file over the limit = %v, want it named over 3.75 MB", err)
	}
	if after := logged(t, h.log); len(after) != len(before) {
		t.Fatalf("log went from %d to %d events, want it unchanged", len(before), len(after))
	}
	if lines := userLines(t, h.stdin); len(lines) != 0 {
		t.Fatalf("%d user lines reached claude, want none", len(lines))
	}
	if _, err := SendMessage(ctxT(t), h.socket, Message{Text: "see", Files: []string{most}}); err != nil {
		t.Fatalf("send of a file at the limit = %v, want it sent", err)
	}
	if encoded := base64.StdEncoding.EncodedLen(MaxImage); encoded > 5<<20 {
		t.Fatalf("an image at the limit is %d bytes in base64, over the API's 5 MB", encoded)
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestImagesToAnOldHostAreAnError(t *testing.T) {
	t.Parallel()
	socket := filepath.Join(socketDir(t), "old.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			bufio.NewReader(conn).ReadBytes('\n')
			fmt.Fprintln(conn, `{"ok":true,"error":""}`)
			conn.Close()
		}
	}()
	if _, err := SendMessage(ctxT(t), socket, Message{Text: "see", Files: []string{"dot.png"}}); err == nil || err.Error() != "this thread's host is too old for images" {
		t.Fatalf("send of an image = %v, want the host named too old", err)
	}
	if err := Send(ctxT(t), socket, "hi"); err != nil {
		t.Fatalf("send of text = %v, want it taken", err)
	}
}

func TestInterruptDropsWhatClaudeNoLongerHolds(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	sendMessage(t, h.socket, "slow")
	waitKind(t, events, chat.KindMessage)
	lost := sendMessage(t, h.socket, "lost")
	if err := Interrupt(ctxT(t), h.socket); err != nil {
		t.Fatal(err)
	}
	if e := waitKind(t, events, chat.KindUnsent); e.ID != lost || e.Text != "lost" {
		t.Fatalf("event = %+v, want the dropped message logged unsent", e)
	}
	waitKind(t, events, chat.KindTurnEnd)
	if err := SendNow(ctxT(t), h.socket, lost); err == nil {
		t.Fatal("the message the interrupt dropped is still queued")
	}
	after := sendMessage(t, h.socket, "after")
	if e := waitKind(t, events, chat.KindUser); e.ID != after {
		t.Fatalf("event = %+v, want the next message logged as the user's at once", e)
	}
}

// modes are the permission modes the host's log holds, in order.
func modes(t *testing.T, log string) []string {
	t.Helper()
	events, err := chat.ReadLog(log, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range events {
		if e.Kind == chat.KindMode {
			out = append(out, e.Text)
		}
	}
	return out
}

func modeRequests(t *testing.T, stdin string) []string {
	t.Helper()
	var out []string
	for _, l := range stdinLines(t, stdin) {
		if strings.Contains(l, `"subtype":"set_permission_mode"`) {
			out = append(out, l)
		}
	}
	return out
}

func TestModeSetsPermissionMode(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	if err := SetMode(ctxT(t), h.socket, "plan"); err != nil {
		t.Fatal(err)
	}
	if got := modeRequests(t, h.stdin); len(got) != 1 || !strings.Contains(got[0], `"mode":"plan"`) {
		t.Fatalf("stdin = %q, want one request for plan", got)
	}
	if e := waitKind(t, events, chat.KindMode); e.Text != "plan" {
		t.Fatalf("mode = %+v, want plan", e)
	}
	// After a turn, Claude's own report of the change has been read too.
	sendMessage(t, h.socket, "hi")
	waitKind(t, events, chat.KindTurnEnd)
	if got := modes(t, h.log); !slices.Equal(got, []string{"plan"}) {
		t.Errorf("logged modes = %q, want plan once", got)
	}
	eventually(t, "the mode in the pane", func() bool { return strings.Contains(h.echo.String(), "permission mode: plan") })
}

// userTexts are the texts of the user messages written to Claude, in order.
func userTexts(t *testing.T, stdin string) []string {
	t.Helper()
	var out []string
	for _, l := range stdinLines(t, stdin) {
		var line struct {
			Type    string `json:"type"`
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal([]byte(l), &line) != nil || line.Type != "user" {
			continue
		}
		var blocks []struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(line.Message.Content, &blocks); err != nil || len(blocks) == 0 {
			t.Fatalf("user line %q has no content blocks", l)
		}
		out = append(out, blocks[0].Text)
	}
	return out
}

func TestModeChangeTellsClaudeWithItsNextMessage(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, from, to, note string
	}{
		{"Read to Write", "plan", "default", prompts.Write()},
		{"Write to Read", "default", "plan", prompts.Read()},
		{"no change", "plan", "plan", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := startHost(t, "ORC_FAKE_MODE="+tt.from)
			events := subscribe(t, h.socket, 0)
			waitKind(t, events, chat.KindInit)
			waitKind(t, events, chat.KindMode)

			if err := SetMode(ctxT(t), h.socket, tt.to); err != nil {
				t.Fatal(err)
			}
			sendMessage(t, h.socket, "first")
			waitKind(t, events, chat.KindTurnEnd)
			sendMessage(t, h.socket, "second")
			waitKind(t, events, chat.KindTurnEnd)

			want := []string{"first", "second"}
			if tt.note != "" {
				want[0] = prompts.AccessChange(tt.note, "first")
			}
			if got := userTexts(t, h.stdin); !slices.Equal(got, want) {
				t.Errorf("user messages = %q, want %q", got, want)
			}
			logged, err := chat.ReadLog(h.log, 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range logged {
				if e.Kind == chat.KindUser && strings.Contains(e.Text, "access") {
					t.Errorf("the chat log holds the note: %+v", e)
				}
			}
		})
	}
}

func TestModeIsRefusedDuringATurn(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	sendMessage(t, h.socket, "slow")
	waitKind(t, events, chat.KindMessage)
	err := SetMode(ctxT(t), h.socket, "default")
	if refused := (*Refused)(nil); !errors.As(err, &refused) || refused.Reason != "Change access when the turn ends" {
		t.Fatalf("err = %v, want the host's refusal", err)
	}
	waitKind(t, events, chat.KindTurnEnd)
	if got := modeRequests(t, h.stdin); len(got) != 0 {
		t.Errorf("stdin = %q, want no mode request", got)
	}
	if got := modes(t, h.log); len(got) != 0 {
		t.Errorf("logged modes = %q, want none", got)
	}
}

func TestModeReportsClaudesError(t *testing.T) {
	t.Parallel()
	h := startHost(t, "ORC_FAKE_REFUSE_MODE=1")
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	err := SetMode(ctxT(t), h.socket, "default")
	if refused := (*Refused)(nil); !errors.As(err, &refused) || !strings.Contains(refused.Reason, "was not launched with --dangerously-skip-permissions") {
		t.Fatalf("err = %v, want Claude's reason", err)
	}
	sendMessage(t, h.socket, "hi")
	waitKind(t, events, chat.KindTurnEnd)
	if got := modes(t, h.log); len(got) != 0 {
		t.Errorf("logged modes = %q, want none", got)
	}
}

// readyAgent answers a change of access at once.
type readyAgent struct{ agent.Connection }

func (readyAgent) SetAccess(_ thread.Access, done func(error)) error {
	done(nil)
	return nil
}

func TestAModeChangeAnsweredInTimeCountsOnASlowMac(t *testing.T) {
	h := &host{agent: claude.Provider{}, conn: readyAgent{}, mode: "plan", requestTimeout: time.Nanosecond}
	for range 200 {
		if err := h.setMode("plan"); err != nil {
			t.Fatalf("the agent has the access, but setMode = %v", err)
		}
	}
}

func TestModeTakesOnlyPlanOrDefault(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	for _, mode := range []string{"bypassPermissions", "acceptEdits", ""} {
		if err := SetMode(ctxT(t), h.socket, mode); err == nil {
			t.Errorf("%q: the host took it", mode)
		}
	}
	if got := modeRequests(t, h.stdin); len(got) != 0 {
		t.Errorf("stdin = %q, want no mode request", got)
	}
}

// decidesPerRequest is claude as an agent that changes to Full as it runs.
type decidesPerRequest struct{ claude.Provider }

func (decidesPerRequest) Capabilities() agent.Capabilities { return agent.Capabilities{} }

func TestModeTakesFullForAnAgentThatNeedsNoRestart(t *testing.T) {
	t.Parallel()
	h := startHostTuned(t, "", nil, func(c *Config) { c.Agent = decidesPerRequest{} }, "ORC_FAKE_MODE=default")
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)
	waitKind(t, events, chat.KindMode)

	if err := SetMode(ctxT(t), h.socket, "bypassPermissions"); err != nil {
		t.Fatal(err)
	}
	if e := waitKind(t, events, chat.KindMode); e.Text != "bypassPermissions" {
		t.Errorf("mode = %q, want bypassPermissions", e.Text)
	}
	sendMessage(t, h.socket, "hi")
	waitKind(t, events, chat.KindTurnEnd)
	if got := userTexts(t, h.stdin); !slices.Equal(got, []string{"hi"}) {
		t.Errorf("user messages = %q, want no note of plan mode, which was off", got)
	}
	if err := SetMode(ctxT(t), h.socket, "acceptEdits"); err == nil {
		t.Error("the host took acceptEdits")
	}
}

func flagRequests(t *testing.T, stdin string) []string {
	t.Helper()
	var out []string
	for _, l := range stdinLines(t, stdin) {
		if strings.Contains(l, `"subtype":"apply_flag_settings"`) {
			out = append(out, l)
		}
	}
	return out
}

func TestFlagsApplySettingsAlsoDuringATurn(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	sendMessage(t, h.socket, "slow")
	waitKind(t, events, chat.KindMessage)
	if err := ApplyFlags(ctxT(t), h.socket, map[string]any{"fastMode": true}); err != nil {
		t.Fatal(err)
	}
	if err := ApplyFlags(ctxT(t), h.socket, map[string]any{"fastMode": nil, "effortLevel": "xhigh", "ultracode": false}); err != nil {
		t.Fatal(err)
	}
	waitKind(t, events, chat.KindTurnEnd)
	got := flagRequests(t, h.stdin)
	if len(got) != 2 || !strings.Contains(got[0], `"settings":{"fastMode":true}`) || !strings.Contains(got[1], `"settings":{"effortLevel":"xhigh","fastMode":null,"ultracode":false}`) {
		t.Fatalf("stdin = %q, want the two requests", got)
	}
}

func TestFlagsReportClaudesReasonWithoutItsRequestName(t *testing.T) {
	t.Parallel()
	h := startHost(t, "ORC_FAKE_REFUSE_FLAGS=1")
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	err := ApplyFlags(ctxT(t), h.socket, map[string]any{"ultracode": true})
	if refused := (*Refused)(nil); !errors.As(err, &refused) || refused.Reason != "ultracode is not available for this session (claude-haiku-4-5 does not support it)" {
		t.Fatalf("err = %v, want Claude's reason", err)
	}
}

func TestFlagsTakeSettings(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	if err := ApplyFlags(ctxT(t), h.socket, nil); err == nil {
		t.Error("the host took no settings")
	}
	if got := flagRequests(t, h.stdin); len(got) != 0 {
		t.Errorf("stdin = %q, want no request", got)
	}
}

func TestHoldIsRefusedWhileATurnRunsOrAMessageWaits(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)
	idle := func() bool {
		t.Helper()
		ok, err := Hold(ctxT(t), h.socket)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}

	sendMessage(t, h.socket, "slow")
	if idle() {
		t.Error("idle once a message is written, before Claude answers")
	}
	waitKind(t, events, chat.KindTurnEnd)
	sendMessage(t, h.socket, "ask")
	waitKind(t, events, chat.KindApproval)
	if idle() {
		t.Error("idle while an approval waits")
	}
	// Neither busy answer held the host.
	if err := Answer(ctxT(t), h.socket, "r1", true, ""); err != nil {
		t.Fatal(err)
	}
	waitKind(t, events, chat.KindTurnEnd)
	sendMessage(t, h.socket, "hi")
	waitKind(t, events, chat.KindTurnEnd)
}

func TestHoldRefusesInputUntilTheHostExits(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	idle, err := Hold(ctxT(t), h.socket)
	if err != nil || !idle {
		t.Fatalf("Hold = %v, %v, want idle", idle, err)
	}
	restarting := func(what string, err error) {
		t.Helper()
		if refused := (*Refused)(nil); !errors.As(err, &refused) || refused.Reason != "This thread is restarting" {
			t.Errorf("%s: err = %v, want the host's refusal", what, err)
		}
	}
	restarting("send", Send(ctxT(t), h.socket, "keep this"))
	if _, err := SendMessage(ctxT(t), h.socket, Message{Text: "keep this", From: "main/aaaaaaaa"}); !errors.Is(err, ErrRestarting) {
		t.Errorf("send from a thread: err = %v, want ErrRestarting", err)
	}
	restarting("answer", Answer(ctxT(t), h.socket, "r1", true, ""))
	restarting("mode", SetMode(ctxT(t), h.socket, "plan"))
	for _, line := range stdinLines(t, h.stdin) {
		if strings.Contains(line, "keep this") || strings.Contains(line, "set_permission_mode") {
			t.Errorf("stdin has %s, want nothing written once held", line)
		}
	}
	logged, err := chat.ReadLog(h.log, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range logged {
		if e.Kind == chat.KindUser || e.Kind == chat.KindQueued || e.Kind == chat.KindMode {
			t.Errorf("log has %+v, want nothing logged once held", e)
		}
	}
}

func TestOnlyAStopTheAppPlannedIsNoError(t *testing.T) {
	t.Parallel()
	planStop := func(reason, text string) func(*testing.T, *testHost) {
		return func(t *testing.T, h *testHost) {
			if err := PlanStop(ctxT(t), h.socket, reason, text); err != nil {
				t.Fatal(err)
			}
		}
	}
	cancel := func(h *testHost) error { h.cancel(); return nil }
	crash := func(h *testHost) error { return Send(context.Background(), h.socket, "crash") }
	cases := []struct {
		name string
		plan func(*testing.T, *testHost)
		stop func(*testHost) error
		want chat.Event // Text is checked only when set
	}{
		{"a planned settle", planStop(chat.StopSettle, ""), cancel, chat.Event{Kind: chat.KindExit, Stop: chat.StopSettle}},
		{"the owner's settle", planStop(chat.StopSettle, chat.ByOwner), cancel, chat.Event{Kind: chat.KindExit, Stop: chat.StopSettle, Text: chat.ByOwner}},
		{"a planned restart", func(t *testing.T, h *testHost) {
			if idle, err := Hold(ctxT(t), h.socket); err != nil || !idle {
				t.Fatalf("Hold = %v, %v, want idle", idle, err)
			}
			planStop(chat.StopRestart, "full")(t, h)
		}, cancel, chat.Event{Kind: chat.KindExit, Stop: chat.StopRestart, Text: "full"}},
		{"a signal from outside", func(*testing.T, *testHost) {}, cancel, chat.Event{Kind: chat.KindExit, Error: true}},
		{"a crash", func(*testing.T, *testHost) {}, crash, chat.Event{Kind: chat.KindExit, Text: "exit status 3", Error: true}},
		// The host cannot tell a crash from the stop it was told of; the stop comes a moment after the op.
		{"a crash after a planned stop", planStop(chat.StopSettle, ""), crash, chat.Event{Kind: chat.KindExit, Stop: chat.StopSettle}},
		{"a released stop", func(t *testing.T, h *testHost) {
			if _, err := Hold(ctxT(t), h.socket); err != nil {
				t.Fatal(err)
			}
			planStop(chat.StopRestart, "full")(t, h)
			if err := Release(ctxT(t), h.socket); err != nil {
				t.Fatal(err)
			}
			if err := Send(ctxT(t), h.socket, "hi"); err != nil {
				t.Errorf("a send after the release = %v, want it taken", err)
			}
		}, cancel, chat.Event{Kind: chat.KindExit, Error: true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := startHost(t)
			waitKind(t, subscribe(t, h.socket, 0), chat.KindInit)
			c.plan(t, h)
			if err := c.stop(h); err != nil {
				t.Fatal(err)
			}
			select {
			case <-h.done:
				h.done <- nil
			case <-time.After(10 * time.Second):
				t.Fatal("Run did not return")
			}
			logged, err := chat.ReadLog(h.log, 0)
			if err != nil {
				t.Fatal(err)
			}
			got := logged[len(logged)-1]
			got.Seq, got.At = 0, 0
			if c.want.Text == "" && got.Stop == "" {
				got.Text = ""
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("the exit = %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestAStopNeedsAReason(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	if err := PlanStop(ctxT(t), h.socket, "nap", ""); err == nil || !strings.Contains(err.Error(), `not "nap"`) {
		t.Errorf("PlanStop = %v, want the reason refused", err)
	}
	if err := PlanStop(ctxT(t), h.socket, chat.StopSettle, "full"); err == nil || !strings.Contains(err.Error(), `not "full"`) {
		t.Errorf("PlanStop = %v, want a settle's text refused", err)
	}
}

func TestEachRunStartsTheLog(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	logged, err := chat.ReadLog(h.log, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(logged) == 0 || logged[0].Kind != chat.KindStart {
		t.Fatalf("log = %+v, want the run's start first, written before the socket listens", logged)
	}
}

func TestGone(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		listen   func(t *testing.T, socket string) (stop func())
		wantGone bool
	}{
		{"no socket", func(*testing.T, string) func() { return func() {} }, true},
		{"a socket nothing listens on", func(t *testing.T, socket string) func() {
			ln, err := net.Listen("unix", socket)
			if err != nil {
				t.Fatal(err)
			}
			ln.(*net.UnixListener).SetUnlinkOnClose(false)
			ln.Close()
			return func() {}
		}, true},
		{"a listener that closes", func(t *testing.T, socket string) func() {
			ln, err := net.Listen("unix", socket)
			if err != nil {
				t.Fatal(err)
			}
			time.AfterFunc(200*time.Millisecond, func() { ln.Close() })
			return func() { ln.Close() }
		}, true},
		{"a listener that stays", func(t *testing.T, socket string) func() {
			ln, err := net.Listen("unix", socket)
			if err != nil {
				t.Fatal(err)
			}
			return func() { ln.Close() }
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			socket := filepath.Join(socketDir(t), "s")
			defer tt.listen(t, socket)()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if err := Gone(ctx, socket); (err == nil) != tt.wantGone {
				t.Errorf("Gone = %v, want gone %v", err, tt.wantGone)
			}
		})
	}
}

func TestGoneWaitsForTheExitInTheLog(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	h.cancel()
	if err := Gone(ctxT(t), h.socket); err != nil {
		t.Fatal(err)
	}
	logged, err := chat.ReadLog(h.log, 0)
	if err != nil {
		t.Fatal(err)
	}
	if last := logged[len(logged)-1]; last.Kind != chat.KindExit {
		t.Errorf("last event once the host is gone = %s, want exit", last.Kind)
	}
}

const checkpoints = "CLAUDE_CODE_ENABLE_SDK_FILE_CHECKPOINTING=1"

// turns sends each text as a turn of its own, waits for each turn's end, and returns the messages' ids.
func turns(t *testing.T, h *testHost, events <-chan chat.Event, texts ...string) []string {
	t.Helper()
	var ids []string
	for _, text := range texts {
		ids = append(ids, sendMessage(t, h.socket, text))
		waitKind(t, events, chat.KindTurnEnd)
	}
	return ids
}

// rewindRequests are claude's stdin control requests to rewind, in the order they came.
func rewindRequests(t *testing.T, stdin string) []fakeLine {
	t.Helper()
	var out []fakeLine
	for _, raw := range stdinLines(t, stdin) {
		var l fakeLine
		if json.Unmarshal([]byte(raw), &l) == nil && strings.HasPrefix(l.Request.Subtype, "rewind_") {
			out = append(out, l)
		}
	}
	return out
}

func refusal(err error) string {
	if refused := (*Refused)(nil); errors.As(err, &refused) {
		return refused.Reason
	}
	return ""
}

func TestRewindTakesTheConversationBack(t *testing.T) {
	t.Parallel()
	h := startHost(t, checkpoints)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)
	ids := turns(t, h, events, "one", "two", "three")

	prefill, err := Rewind(ctxT(t), h.socket, ids[1], "")
	if err != nil || prefill != "two" {
		t.Fatalf("Rewind = %q, %v, want the message's text", prefill, err)
	}
	reqs := rewindRequests(t, h.stdin)
	if len(reqs) != 1 || reqs[0].Request.Subtype != "rewind_conversation" || reqs[0].Request.Target != ids[1] || reqs[0].Request.LastSeen != ids[2] {
		t.Fatalf("requests = %+v, want one conversation rewind to two, three the newest message", reqs)
	}
	if got := logged(t, h.log, chat.KindRewind); len(got) != 1 || got[0].ID != ids[1] {
		t.Fatalf("logged rewinds = %+v, want one to two", got)
	}
	// Three went with two, and the newest message Claude holds is now one.
	if _, err := Rewind(ctxT(t), h.socket, ids[2], ""); refusal(err) != "Claude's conversation no longer holds this message" {
		t.Errorf("rewind to a rewound message: %v", err)
	}
	four := turns(t, h, events, "four")
	if _, err := Rewind(ctxT(t), h.socket, ids[0], ""); err != nil {
		t.Fatal(err)
	}
	if reqs := rewindRequests(t, h.stdin); len(reqs) != 2 || reqs[1].Request.Target != ids[0] || reqs[1].Request.LastSeen != four[0] {
		t.Errorf("requests = %+v, want the second to name four the newest message", reqs)
	}
}

func TestRewindPutsTheFilesBackFirst(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("after"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := startHost(t, checkpoints, "ORC_FAKE_REWIND_FILES="+file)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)
	ids := turns(t, h, events, "one", "two")

	changes, err := PreviewRewind(ctxT(t), h.socket, ids[1], "")
	if err != nil || !slices.Equal(changes.Files, []string{file}) || changes.Insertions != 3 || changes.Deletions != 1 {
		t.Fatalf("PreviewRewind = %+v, %v", changes, err)
	}
	if data, _ := os.ReadFile(file); string(data) != "after" {
		t.Fatalf("the dry run changed the file: %q", data)
	}
	if got := logged(t, h.log, chat.KindRewind); len(got) != 0 {
		t.Fatalf("the dry run logged %+v", got)
	}

	if _, err := Rewind(ctxT(t), h.socket, ids[1], dir); err != nil {
		t.Fatal(err)
	}
	var steps []string
	for _, l := range rewindRequests(t, h.stdin) {
		steps = append(steps, fmt.Sprintf("%s dry=%v %s%s", l.Request.Subtype, l.Request.DryRun, l.Request.UserMessageID, l.Request.Target))
	}
	want := []string{"rewind_files dry=true " + ids[1], "rewind_files dry=true " + ids[1], "rewind_files dry=false " + ids[1], "rewind_conversation dry=false " + ids[1]}
	if !slices.Equal(steps, want) {
		t.Errorf("requests =\n%s\nwant the preview, then a dry run, the files and the conversation:\n%s", strings.Join(steps, "\n"), strings.Join(want, "\n"))
	}
	if data, _ := os.ReadFile(file); string(data) != "before" {
		t.Errorf("file = %q, want it put back", data)
	}
	if got := logged(t, h.log, chat.KindRewind); len(got) != 1 || got[0].ID != ids[1] {
		t.Errorf("logged rewinds = %+v", got)
	}
}

func TestRewindLeavesFilesOutsideTheFolder(t *testing.T) {
	t.Parallel()
	dir, elsewhere := t.TempDir(), t.TempDir()
	inside, outsider := filepath.Join(dir, "a.txt"), filepath.Join(elsewhere, "b.txt")
	for _, f := range []string{inside, outsider} {
		if err := os.WriteFile(f, []byte("after"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h := startHost(t, checkpoints, "ORC_FAKE_REWIND_FILES="+inside+","+outsider)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)
	ids := turns(t, h, events, "one")

	_, err := Rewind(ctxT(t), h.socket, ids[0], dir)
	if !strings.Contains(refusal(err), outsider+", which is outside "+dir) {
		t.Fatalf("err = %v, want the file outside named", err)
	}
	if reqs := rewindRequests(t, h.stdin); len(reqs) != 1 || !reqs[0].Request.DryRun {
		t.Errorf("requests = %+v, want only the dry run", reqs)
	}
	for _, f := range []string{inside, outsider} {
		if data, _ := os.ReadFile(f); string(data) != "after" {
			t.Errorf("%s = %q, want it left", f, data)
		}
	}
	if got := logged(t, h.log, chat.KindRewind); len(got) != 0 {
		t.Errorf("logged rewinds = %+v, want none", got)
	}
}

func TestRewindWithoutCheckpoints(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	h := startHost(t, "CLAUDE_CODE_ENABLE_SDK_FILE_CHECKPOINTING=", "ORC_FAKE_REWIND_FILES="+filepath.Join(dir, "a.txt"))
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)
	ids := turns(t, h, events, "one")

	if changes, err := PreviewRewind(ctxT(t), h.socket, ids[0], ""); err != nil || changes.Reason != "This thread started before file checkpoints" || changes.Files == nil {
		t.Errorf("preview = %+v, %v, want the reason the files cannot rewind", changes, err)
	}
	if _, err := Rewind(ctxT(t), h.socket, ids[0], dir); refusal(err) != "This thread started before file checkpoints" {
		t.Errorf("rewind with the files: %v", err)
	}
	if got := logged(t, h.log, chat.KindRewind); len(got) != 0 {
		t.Fatalf("logged rewinds = %+v, want none", got)
	}
	// The conversation alone rewinds without checkpoints.
	if prefill, err := Rewind(ctxT(t), h.socket, ids[0], ""); err != nil || prefill != "one" {
		t.Errorf("rewind of the conversation = %q, %v", prefill, err)
	}
}

func TestRewindToAStaleTarget(t *testing.T) {
	t.Parallel()
	h := startHost(t, checkpoints, "ORC_FAKE_HELD_ELSEWHERE=1")
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)
	ids := turns(t, h, events, "one", "two")

	_, err := Rewind(ctxT(t), h.socket, ids[0], "")
	if refusal(err) != "A message arrived since; look at the chat and edit again" {
		t.Fatalf("err = %v", err)
	}
	if got := logged(t, h.log, chat.KindRewind); len(got) != 0 {
		t.Errorf("logged rewinds = %+v, want none", got)
	}
}

func TestRewindClaudeDoesNotKnow(t *testing.T) {
	t.Parallel()
	h := startHost(t, checkpoints, "ORC_FAKE_UNSUPPORTED=1")
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)
	ids := turns(t, h, events, "one")

	for what, call := range map[string]func() error{
		"preview": func() error { _, err := PreviewRewind(ctxT(t), h.socket, ids[0], ""); return err },
		"rewind":  func() error { _, err := Rewind(ctxT(t), h.socket, ids[0], ""); return err },
	} {
		err := call()
		if refused := (*Refused)(nil); !errors.As(err, &refused) || !refused.Unsupported || refused.Reason != "This version of Claude Code cannot rewind a thread" {
			t.Errorf("%s: err = %#v, want a refusal that says Claude does not know the request", what, err)
		}
	}
	if got := logged(t, h.log, chat.KindRewind); len(got) != 0 {
		t.Errorf("logged rewinds = %+v, want none", got)
	}
}

func TestRewindIsRefusedDuringATurn(t *testing.T) {
	t.Parallel()
	h := startHost(t, checkpoints)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)
	ids := turns(t, h, events, "one")

	sendMessage(t, h.socket, "slow")
	waitKind(t, events, chat.KindMessage)
	if _, err := PreviewRewind(ctxT(t), h.socket, ids[0], ""); refusal(err) != "Edit when the turn ends" {
		t.Errorf("preview: %v", err)
	}
	if _, err := Rewind(ctxT(t), h.socket, ids[0], ""); refusal(err) != "Edit when the turn ends" {
		t.Errorf("rewind: %v", err)
	}
	waitKind(t, events, chat.KindTurnEnd)
	if reqs := rewindRequests(t, h.stdin); len(reqs) != 0 {
		t.Errorf("requests = %+v, want none", reqs)
	}
}

func TestMessageWaitsOutARewind(t *testing.T) {
	t.Parallel()
	h := startHost(t, checkpoints, "ORC_FAKE_REWIND_DELAY=500ms")
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)
	ids := turns(t, h, events, "one", "two")

	done := make(chan error, 1)
	go func() {
		_, err := Rewind(context.Background(), h.socket, ids[1], "")
		done <- err
	}()
	eventually(t, "the conversation rewind", func() bool { return len(rewindRequests(t, h.stdin)) == 1 })
	if _, err := SendMessage(ctxT(t), h.socket, Message{Text: "three"}); !errors.Is(err, ErrRewinding) {
		t.Errorf("send during the rewind: %v", err)
	}
	if idle, err := Hold(ctxT(t), h.socket); err != nil || idle {
		t.Errorf("Hold = %v, %v: the host held for a restart during the rewind", idle, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	sendMessage(t, h.socket, "three")
	waitKind(t, events, chat.KindTurnEnd)
}

func TestRewindAfterTheHostStartsAgain(t *testing.T) {
	t.Parallel()
	first := startHost(t, checkpoints)
	events := subscribe(t, first.socket, 0)
	waitKind(t, events, chat.KindInit)
	ids := turns(t, first, events, "one", "two", "three")
	if _, err := Rewind(ctxT(t), first.socket, ids[2], ""); err != nil {
		t.Fatal(err)
	}
	first.cancel()
	<-first.done
	first.done <- nil // for the first host's own clean-up

	again := startHostOn(t, first.log, checkpoints)
	// The new run's Claude resumes a conversation it did not see the host log; the host names the newest message the
	// log says it holds, two, and refuses three, which the rewind took out.
	if _, err := Rewind(ctxT(t), again.socket, ids[2], ""); refusal(err) != "Claude's conversation no longer holds this message" {
		t.Errorf("rewind to the rewound message: %v", err)
	}
	_, _ = Rewind(ctxT(t), again.socket, ids[0], "")
	if reqs := rewindRequests(t, again.stdin); len(reqs) != 1 || reqs[0].Request.Target != ids[0] || reqs[0].Request.LastSeen != ids[1] {
		t.Errorf("requests = %+v, want a rewind to one with two the newest message", reqs)
	}
}

// lateCtx outlasts the host's wait for Claude's answer.
func lateCtx(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestARewindClaudeConfirmsLateIsLogged(t *testing.T) {
	t.Parallel()
	h := startHostTuned(t, "", nil, func(c *Config) { c.RequestTimeout = shortTimeout }, checkpoints, "ORC_FAKE_REWIND_DELAY="+(shortTimeout+500*time.Millisecond).String())
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)
	ids := turns(t, h, events, "one", "two")

	if _, err := Rewind(lateCtx(t), h.socket, ids[1], ""); refusal(err) != "Claude has not answered yet; the chat updates when it does" {
		t.Fatalf("Rewind = %v", err)
	}
	if got := logged(t, h.log, chat.KindRewind); len(got) != 0 {
		t.Fatalf("logged rewinds before Claude answered = %+v", got)
	}
	if _, err := SendMessage(ctxT(t), h.socket, Message{Text: "three"}); !errors.Is(err, ErrRewinding) {
		t.Errorf("send while Claude has not answered: %v", err)
	}
	waitKind(t, events, chat.KindRewind)
	if got := logged(t, h.log, chat.KindRewind); len(got) != 1 || got[0].ID != ids[1] {
		t.Errorf("logged rewinds = %+v, want the rewind to two", got)
	}
	if _, err := Rewind(ctxT(t), h.socket, ids[1], ""); refusal(err) != "Claude's conversation no longer holds this message" {
		t.Errorf("a second rewind to two: %v", err)
	}
	sendMessage(t, h.socket, "three")
	waitKind(t, events, chat.KindTurnEnd)
}

func TestRewindReturnsTheWordsTheOwnerTyped(t *testing.T) {
	t.Parallel()
	h := startHost(t, checkpoints)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)
	id, err := SendMessage(ctxT(t), h.socket, Message{Text: "framed: one", Body: "one"})
	if err != nil {
		t.Fatal(err)
	}
	waitKind(t, events, chat.KindTurnEnd)
	if text, err := Rewind(ctxT(t), h.socket, id, ""); err != nil || text != "one" {
		t.Errorf("Rewind = %q, %v, want the bare words", text, err)
	}
}

func TestAFilesRewindClaudeDoesNotAnswerMayHaveChangedThem(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	h := startHostTuned(t, "", nil, func(c *Config) { c.RequestTimeout = shortTimeout }, checkpoints, "ORC_FAKE_REWIND_FILES="+file, "ORC_FAKE_FILES_DELAY="+(shortTimeout+500*time.Millisecond).String())
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)
	ids := turns(t, h, events, "one")

	if _, err := Rewind(lateCtx(t), h.socket, ids[0], dir); refusal(err) != "The files may have been put back; check them before you edit again" {
		t.Fatalf("Rewind = %v", err)
	}
	for _, r := range rewindRequests(t, h.stdin) {
		if r.Request.Subtype == "rewind_conversation" {
			t.Errorf("the conversation was rewound too")
		}
	}
	if got := logged(t, h.log, chat.KindRewind); len(got) != 0 {
		t.Errorf("logged rewinds = %+v, want none", got)
	}
}

func TestPreviewNamesAFileOutsideTheFolder(t *testing.T) {
	t.Parallel()
	dir, elsewhere := t.TempDir(), t.TempDir()
	outsider := filepath.Join(elsewhere, "b.txt")
	h := startHost(t, checkpoints, "ORC_FAKE_REWIND_FILES="+filepath.Join(dir, "a.txt")+","+outsider)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)
	ids := turns(t, h, events, "one")

	changes, err := PreviewRewind(ctxT(t), h.socket, ids[0], dir)
	if err != nil || !strings.Contains(changes.Reason, outsider+", which is outside "+dir) {
		t.Errorf("PreviewRewind = %+v, %v; want the file outside as the reason", changes, err)
	}
	if changes, err := PreviewRewind(ctxT(t), h.socket, ids[0], ""); err != nil || changes.Reason != "" || len(changes.Files) != 2 {
		t.Errorf("PreviewRewind with no folder = %+v, %v", changes, err)
	}
}

func TestUsageAsksClaude(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	got, err := Usage(ctxT(t), h.socket)
	if err != nil {
		t.Fatal(err)
	}
	var answer struct {
		RateLimits struct {
			SevenDay struct {
				Utilization float64 `json:"utilization"`
			} `json:"seven_day"`
		} `json:"rate_limits"`
	}
	if err := json.Unmarshal(got, &answer); err != nil || answer.RateLimits.SevenDay.Utilization != 96 {
		t.Fatalf("usage = %s, %v; want Claude's answer", got, err)
	}
	asked := 0
	for _, line := range stdinLines(t, h.stdin) {
		if strings.Contains(line, `"subtype":"get_usage"`) {
			asked++
		}
	}
	if asked != 1 {
		t.Errorf("get_usage written %d times, want once", asked)
	}
	if all := logged(t, h.log); len(logged(t, h.log, chat.KindStart, chat.KindInit)) != len(all) {
		t.Errorf("log = %+v, want only the run's start and Claude's init", all)
	}
}

func TestUsageUnsupportedIsSaid(t *testing.T) {
	t.Parallel()
	h := startHost(t, "ORC_FAKE_UNSUPPORTED=1")
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	_, err := Usage(ctxT(t), h.socket)
	if !errors.Is(err, ErrNoUsage) {
		t.Fatalf("err = %v, want ErrNoUsage", err)
	}
	if refused := (*Refused)(nil); !errors.As(err, &refused) || refused.Reason != "This version of Claude Code does not report plan usage" {
		t.Errorf("err = %#v, want the refusal in words", err)
	}
}

func TestUsageDuringATurnDoesNotHoldIt(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	events := subscribe(t, h.socket, 0)
	waitKind(t, events, chat.KindInit)

	sendMessage(t, h.socket, "slow")
	waitKind(t, events, chat.KindMessage)
	if _, err := Usage(ctxT(t), h.socket); err != nil {
		t.Fatalf("usage during a turn: %v", err)
	}
	if ended := logged(t, h.log, chat.KindTurnEnd); len(ended) != 0 {
		t.Fatalf("usage came back after the turn ended: %+v", ended)
	}
	if e := waitKind(t, events, chat.KindTurnEnd); e.Error {
		t.Errorf("turn_end = %+v, want the turn to end as it would", e)
	}
}

func TestUsageOfAnOlderHostSaysSo(t *testing.T) {
	socket := filepath.Join(socketDir(t), "old.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			bufio.NewReader(conn).ReadBytes('\n')
			conn.Write([]byte(`{"ok":false,"error":"unknown op \"usage\""}` + "\n"))
			conn.Close()
		}
	}()
	if _, err := Usage(ctxT(t), socket); !errors.Is(err, ErrHostTooOld) {
		t.Errorf("err = %v, want ErrHostTooOld", err)
	}
}

func TestToldModeIsTheOneTheAgentHeardOf(t *testing.T) {
	start, user := chat.Event{Kind: chat.KindStart}, chat.Event{Kind: chat.KindUser, ID: "u", Text: "go"}
	second := chat.Event{Kind: chat.KindUser, ID: "u2", Text: "on"}
	mode := func(text string) chat.Event { return chat.Event{Kind: chat.KindMode, Text: text} }
	rewind := func(id string) chat.Event { return chat.Event{Kind: chat.KindRewind, ID: id} }
	for _, tt := range []struct {
		name   string
		events []chat.Event
		want   string
	}{
		{"a new thread", nil, ""},
		{"the mode it began in", []chat.Event{start, mode("plan")}, "plan"},
		{"a change with no message after it", []chat.Event{start, mode("plan"), user, mode("default")}, "plan"},
		{"a change and a message", []chat.Event{start, mode("plan"), user, mode("default"), user}, "default"},
		{"a wake with no message", []chat.Event{start, mode("plan"), user, start, mode("default")}, "plan"},
		{"a message before the session", []chat.Event{start, mode("plan"), user, start, user, mode("default")}, "default"},
		{"a session that never opened", []chat.Event{start, mode("plan"), user, start, user}, "plan"},
		{"a message taken back", []chat.Event{start, mode("plan"), user, mode("default"), second, rewind("u2")}, "plan"},
		{"a message before the session taken back", []chat.Event{start, mode("plan"), user, start, second, mode("default"), rewind("u2")}, "plan"},
		{"every message taken back in a later run", []chat.Event{start, mode("plan"), user, start, mode("default"), rewind("u"), mode("plan")}, "default"},
		{"a new agent that heard of none", []chat.Event{start, mode("plan"), user, {Kind: chat.KindStart, Provider: "new", Fresh: true}}, ""},
		{"a new agent", []chat.Event{start, mode("plan"), user, {Kind: chat.KindStart, Provider: "new", Fresh: true}, mode("default"), second}, "default"},
		{"a rewind to a message the log does not hold", []chat.Event{start, mode("plan"), user, mode("default"), second, rewind("u9")}, "default"},
	} {
		path := filepath.Join(t.TempDir(), "log.jsonl")
		log, err := chat.OpenLog(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range tt.events {
			if _, err := log.Append(e); err != nil {
				t.Fatal(err)
			}
		}
		log.Close()
		if got := toldMode(path, "new"); got != tt.want {
			t.Errorf("%s: toldMode = %q, want %q", tt.name, got, tt.want)
		}
	}
}

// changedLog is the chat log of a thread that another agent ran, and the id of the owner's message in it.
func changedLog(t *testing.T) (path, message string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "chat.jsonl")
	log, err := chat.OpenLog(path)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	for _, e := range []chat.Event{
		{Kind: chat.KindStart, Provider: "other"},
		{Kind: chat.KindMode, Text: "plan"},
		{Kind: chat.KindUser, ID: "old", Text: "The word is plum"},
		{Kind: chat.KindMessage, ID: "m", UUID: "r", Text: "Plum it is"},
		{Kind: chat.KindTurnEnd},
		{Kind: chat.KindExit, Stop: chat.StopRestart},
	} {
		if _, err := log.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	return path, "old"
}

// earlierToken is the token in the line that ends the earlier chat in the message.
func earlierToken(t *testing.T, message string) string {
	t.Helper()
	m := regexp.MustCompile(`(?m)^--- end of the earlier chat (\S{20,}) ---$`).FindStringSubmatch(message)
	if m == nil {
		t.Fatalf("no line with a token ends the earlier chat in %q", message)
	}
	return m[1]
}

const changedHistory = "[user]\nThe word is plum\n\n[agent]\nPlum it is"

func TestANewAgentGetsTheChatWithItsFirstMessage(t *testing.T) {
	t.Parallel()
	log, old := changedLog(t)
	h := startHostTuned(t, log, nil, func(c *Config) { c.Fresh, c.Model = true, "haiku" })
	events := subscribe(t, h.socket, 0)
	starts := logged(t, h.log, chat.KindStart)
	if got := starts[1]; !got.Fresh || got.Model != "haiku" || got.Provider != "claude" {
		t.Errorf("start = %+v, want a fresh one on haiku", got)
	}
	waitKind(t, events, chat.KindTurnEnd)
	first := sendMessage(t, h.socket, "What is the word?")
	waitKind(t, events, chat.KindTurnEnd)
	sendMessage(t, h.socket, "And now?")
	waitKind(t, events, chat.KindTurnEnd)
	if _, err := Rewind(ctxT(t), h.socket, first, ""); err != nil {
		t.Fatal(err)
	}
	sendMessage(t, h.socket, "Once more")
	waitKind(t, events, chat.KindTurnEnd)
	got := userTexts(t, h.stdin)
	if len(got) != 3 {
		t.Fatalf("claude was told %q, want 3 messages", got)
	}
	one, two := earlierToken(t, got[0]), earlierToken(t, got[2])
	if one == two {
		t.Errorf("two sends have the token %s, want a new one for each", one)
	}
	want := []string{prompts.EarlierChat(one, changedHistory, 0, "What is the word?"), "And now?", prompts.EarlierChat(two, changedHistory, 0, "Once more")}
	if !slices.Equal(got, want) {
		t.Errorf("claude was told %q, want %q", got, want)
	}
	if users := logged(t, h.log, chat.KindUser); users[1].Text != "What is the word?" || users[1].Body != "" {
		t.Errorf("the log holds %+v, want the message as typed", users[1])
	}
	if _, err := Rewind(ctxT(t), h.socket, old, ""); refusal(err) != "This message is from before the thread changed to Claude, so the chat cannot go back to it" {
		t.Errorf("Rewind to before the change = %v", err)
	}
}

func TestALaterRunGivesTheChatWhenNoMessageWent(t *testing.T) {
	t.Parallel()
	log, _ := changedLog(t)
	first := startHostTuned(t, log, nil, func(c *Config) { c.Fresh = true })
	first.cancel()
	first.done <- <-first.done
	for i, text := range []string{"one", "two"} {
		h := startHostOn(t, log)
		sendMessage(t, h.socket, text)
		eventually(t, "the turn's end", func() bool { return len(logged(t, log, chat.KindTurnEnd)) == i+2 })
		got, want := userTexts(t, h.stdin), text
		if i == 0 {
			want = prompts.EarlierChat(earlierToken(t, got[0]), changedHistory, 0, text)
		}
		if !slices.Equal(got, []string{want}) {
			t.Errorf("run %d was told %q, want %q", i, got, want)
		}
		h.cancel()
		h.done <- <-h.done
	}
}
