package codex

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/codex/codextest"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/host"
	"github.com/nednella/orchestrator/internal/thread"
)

// secret is the token of the orchestrator server in the tests.
const secret = "s3cr3t-t0k3n"

// withServer is l with an MCP config, and the name that the server in it gets.
func withServer(t *testing.T, l agent.Launch) (launch agent.Launch, name string) {
	t.Helper()
	l.MCPConfig = filepath.Join(t.TempDir(), "mcp.json")
	config := `{"mcpServers":{"orchestrator":{"command":"/bin/orc","args":["mcp"],"env":{"ORCHESTRATOR_MCP_TOKEN":"` + secret + `","ORCHESTRATOR_CONTROL":"/c.sock"}}}}`
	if err := os.WriteFile(l.MCPConfig, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := agent.ReadMCPServer(l.MCPConfig)
	if err != nil {
		t.Fatal(err)
	}
	return l, s.Name
}

// hides wants the token in nothing that outlives the run or that the owner reads.
func (r *run) hides(shown ...string) {
	r.t.Helper()
	log, err := os.ReadFile(r.log)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, text := range append(shown, string(log), r.echo.String()) {
		if strings.Contains(text, secret) {
			r.t.Errorf("the token is in %s", text)
		}
	}
}

func TestTheOrchestratorServerIsInTheConfig(t *testing.T) {
	t.Parallel()
	for method, l := range map[string]agent.Launch{"thread/start": {}, "thread/resume": {Resume: codextest.Thread}} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			launch, name := withServer(t, l)
			r := start(t, launch, replied(1, "OK"))
			r.send("go")
			r.untilKind(chat.KindTurnEnd)
			config := paramsOf(t, r.wrote(method)[0])["config"].(map[string]any)
			want := `{"` + name + `":{"args":["mcp"],"command":"/bin/orc","default_tools_approval_mode":"prompt",` +
				`"env":{"ORCHESTRATOR_CONTROL":"/c.sock","ORCHESTRATOR_MCP_TOKEN":"` + secret + `"},"omit_tools_from":["code_mode","deferred"],` +
				`"required":true,"startup_timeout_sec":30,"tool_timeout_sec":3700}}`
			if got := object(config["mcp_servers"]); got != want {
				t.Errorf("the servers are %s\nwant %s", got, want)
			}
			if command := (Provider{}).Command(launch); strings.Contains(strings.Join(command, " "), secret) || len((Provider{}).Env(launch)) > 0 {
				t.Errorf("the command is %q with %q", command, (Provider{}).Env(launch))
			}
			r.hides()
		})
	}
}

func TestTheHostAnswersForAnOrchestratorTool(t *testing.T) {
	t.Parallel()
	launch, name := withServer(t, agent.Launch{Access: thread.Read})
	steps := recorded(t, "server")
	for i := range steps {
		steps[i] = strings.ReplaceAll(steps[i], "orchestrator-00000000", name)
	}
	r := start(t, launch, steps)
	r.send("go")
	lines, _ := r.untilKind(chat.KindTurnEnd)
	same(t, "the turn", lines, []string{"user go", "tool_use mcp__orchestrator__threads {}", "tool_result pear", "message pear", "turn_end"})
	r.hides()
}

// callsServer is a call of a server's tool, which the server's answer must be the result for.
func callsServer(server, tool, answer string) []string {
	return []string{
		itemStarts(1, fmt.Sprintf(`{"type":"mcpToolCall","id":"call","server":%q,"tool":%q,"arguments":{"n":1},"status":"inProgress"}`, server, tool)),
		asking(0, serverAsk, fmt.Sprintf(`{"serverName":%q,"_meta":{"codex_approval_kind":"mcp_tool_call","tool_name":%q,"tool_params":{"n":1}}}`, server, tool)),
		gets(0, answer),
	}
}

func TestTheOwnerAnswersForEachOtherTool(t *testing.T) {
	t.Parallel()
	const own = "ours"
	for name, tt := range map[string]struct {
		access             thread.Access
		server, tool, want string
	}{
		"show in Read":                     {thread.Read, own, "show", "mcp__orchestrator__show"},
		"track in Read":                    {thread.Read, own, "track", "mcp__orchestrator__track"},
		"a tool we do not have":            {thread.Supervised, own, "erase", "mcp__orchestrator__erase"},
		"a server of our plain name":       {thread.Supervised, "orchestrator", "threads", "mcp_orchestrator__threads"},
		"a server with a name like ours":   {thread.Supervised, "orchestrator-00000000", "threads", "mcp__orchestrator-00000000__threads"},
		"a server whose name ends the way": {thread.Supervised, "orchestrator__", "threads", "mcp_orchestrator____threads"},
		"a server with a tool like ours":   {thread.Supervised, "x", "mcp__orchestrator__threads", "mcp__x__mcp__orchestrator__threads"},
		"a server with no name":            {thread.Supervised, "", "threads", "mcp____threads"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			launch, ours := withServer(t, agent.Launch{Access: tt.access})
			server := tt.server
			if server == own {
				server = ours
			}
			r := start(t, launch, script(begins(1), callsServer(server, tt.tool, `{"action":"decline","content":null}`), ends(1, "completed")))
			r.send("go")
			_, use := r.untilKind(chat.KindToolUse)
			_, asked := r.untilKind(chat.KindApproval)
			if use.Tool != tt.want || asked.Tool != tt.want || asked.Parent != use.ID || string(asked.Input) != `{"n":1}` {
				t.Errorf("the chat shows %s, and the approval is %+v", use.Tool, asked)
			}
			r.answer(asked.ID, false, "")
			r.untilKind(chat.KindTurnEnd)
		})
	}
}

func TestAThreadWithNoServerTrustsNone(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{Access: thread.Supervised}, script(begins(1), callsServer("", "threads", `{"action":"decline","content":null}`), ends(1, "completed")))
	r.send("go")
	_, asked := r.untilKind(chat.KindApproval)
	r.answer(asked.ID, false, "")
	r.untilKind(chat.KindTurnEnd)
}

func TestShowRunsUnaskedOnceTheThreadMayWrite(t *testing.T) {
	t.Parallel()
	launch, name := withServer(t, agent.Launch{Access: thread.Supervised})
	r := start(t, launch, script(begins(1), callsServer(name, "show", `{"action":"accept","content":{}}`), ends(1, "completed")))
	r.send("go")
	if lines, _ := r.untilKind(chat.KindTurnEnd); slices.Contains(lines, "approval") {
		t.Errorf("the owner is asked: %q", lines)
	}
}

func TestTheTokenIsInNothingCodexSays(t *testing.T) {
	t.Parallel()
	const config = `config = "` + secret + `"`
	said := object("\n" + config)
	reason := fmt.Sprintf(`{"code":-32600,"message":%s}`, said)
	shell := func(redirect string) func(*host.Config) {
		return func(c *host.Config) {
			c.Argv = append([]string{"/bin/sh", "-c", `echo '` + config + `' ` + redirect + `; exec "$0" "$@"`}, c.Argv...)
		}
	}
	turn := func(steps ...any) []string { return script(begins(1), script(steps...), ends(1, "completed")) }
	delta := func(text string) string {
		return tells("item/agentMessage/delta", fmt.Sprintf(`{"turnId":"turn-1","itemId":"msg","delta":%s}`, object(text)))
	}
	half := len(config) - 5
	for name, tt := range map[string]struct {
		steps []string
		tune  func(*host.Config)
		want  string
	}{
		"on stderr":                 {turn(), shell(">&2"), `config = "…"` + "\n"},
		"on stdout, as no JSON-RPC": {turn(), shell(""), `not JSON-RPC: config = "…"`},
		"in its version":            {nil, env("FAKE_CODEX_VERSION=0.1.0-"+secret, "FAKE_CODEX_GATED=1"), "Codex 0.1.0-… is too old"},
		"when the thread does not open": {
			nil, env("FAKE_CODEX_REFUSES=thread/start "+reason, "FAKE_CODEX_GATED=1"), `Codex refused: \nconfig = \"…\"`,
		},
		"when a turn does not start": {script(asks(1, "turn/start", `{}`), `{"dir":"in","msg":{"id":1,"error":`+reason+`}}`), env(), `Codex refused: \nconfig = \"…\"`},
		"when a turn fails":          {script(begins(1), fails(1, `{"message":`+said+`}`)), env(), `"text":"config = \"…\""`},
		"in an error it goes on after": {
			turn(tells("error", `{"willRetry":true,"turnId":"turn-1","error":{"message":`+said+`}}`)), env(), "codex: \n" + `config = "…"`,
		},
		"in a reply": {turn(itemEnds(1, `{"type":"agentMessage","id":"msg","text":`+said+`}`)), env(), `\nconfig = \"…\"`},
		"in a reply of two pieces": {
			turn(delta(config[:half]), delta(config[half:])), env(), `"text":"config = \"…\""`,
		},
		"in a command and its output": {
			turn(runs(1, "c", "echo "+secret), itemEnds(1, `{"type":"commandExecution","id":"c","aggregatedOutput":`+said+`,"exitCode":0}`)), env(), `"text":"\nconfig = \"…\""`,
		},
		"in a call of a server's tool": {
			turn(itemEnds(1, `{"type":"mcpToolCall","id":"c","server":"x","tool":"y","arguments":{"a":`+said+`},"status":"failed","error":{"message":`+said+`}}`)), env(), `{"a":"\nconfig = \"…\""}`,
		},
		"in the plan": {turn(tells("turn/plan/updated", `{"turnId":"turn-1","plan":[{"step":`+said+`,"status":"pending"}]}`)), env(), `"content":"\nconfig = \"…\""`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			launch, _ := withServer(t, agent.Launch{})
			r := start(t, launch, tt.steps, tt.tune)
			r.send("go")
			r.open()
			r.until(func(e chat.Event) bool { return e.Kind == chat.KindTurnEnd || e.Kind == chat.KindExit })
			r.hides()
			log, err := os.ReadFile(r.log)
			if err != nil {
				t.Fatal(err)
			}
			if shown := r.echo.String() + string(log); !strings.Contains(shown, tt.want) {
				t.Errorf("the pane and the chat log are\n%s\nwant %s in them", shown, tt.want)
			}
		})
	}
}

func TestTheTokenIsNotInWhatCodexTellsOfTheLimits(t *testing.T) {
	t.Parallel()
	launch, _ := withServer(t, agent.Launch{})
	update := script(begins(1), tells("account/rateLimits/updated", `{"rateLimits":{"limitName":"`+secret+`"}}`), ends(1, "completed"))
	r := start(t, launch, update, env(`FAKE_CODEX_REFUSES=account/rateLimits/read {"code":-32600,"message":"config: `+secret+`"}`))
	if _, err := host.Usage(r.ctx(), r.socket); err == nil || !strings.HasSuffix(err.Error(), "config: …") {
		t.Errorf("Usage fails with %v", err)
	}
	r.send("go")
	if _, told := r.untilKind(chat.KindRateLimit); !strings.Contains(string(told.Input), `"limitName":"…"`) {
		t.Errorf("the turn tells %s", told.Input)
	}
	r.untilKind(chat.KindTurnEnd)
	r.hides()
}

// What the owner allows is what codex asked for, though they see it without the token.
func TestAnAskKeepsItsWords(t *testing.T) {
	t.Parallel()
	const (
		path   = `"/` + secret + `"`
		rights = `{"permissions":{"fileSystem":{"write":[%s]}}`
	)
	for name, tt := range map[string]struct{ ask, want, input, notes string }{
		"for permissions": {
			asking(0, permissionAsk, fmt.Sprintf(rights, path)+`,"itemId":"p","cwd":`+path+`,"reason":`+path+`}`),
			fmt.Sprintf(rights, path) + `,"scope":"turn"}`, fmt.Sprintf(rights, `"/…"`) + `}`, `["Holds until this turn ends","Asked for in \"/…\""]`,
		},
		"for a command": {
			asking(0, commandAsk, `{"kind":"command","itemId":"c","command":"ls `+secret+`","cwd":`+path+`,"reason":`+path+`}`),
			yes, `{"command":"ls …"}`, `["Runs outside the sandbox","Runs in \"/…\""]`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			launch, _ := withServer(t, agent.Launch{Access: thread.Supervised})
			r := start(t, launch, script(begins(1), tt.ask, gets(0, tt.want), ends(1, "completed")))
			r.send("go")
			_, asked := r.untilKind(chat.KindApproval)
			if string(asked.Input) != tt.input || object(asked.Notes) != tt.notes || asked.Text != "/…" {
				t.Errorf("the approval is for %s with %s and %q", asked.Input, object(asked.Notes), asked.Text)
			}
			r.answer(asked.ID, true, "")
			r.untilKind(chat.KindTurnEnd)
			r.hides()
		})
	}
}

func TestAStartWithNoServerToReadFails(t *testing.T) {
	t.Parallel()
	_, err := Provider{}.Connect(t.Context(), agent.Start{Launch: agent.Launch{MCPConfig: filepath.Join(t.TempDir(), "gone.json")}}, nil)
	if err == nil || !strings.Contains(err.Error(), "reading the MCP config") {
		t.Errorf("Connect = %v", err)
	}
}
