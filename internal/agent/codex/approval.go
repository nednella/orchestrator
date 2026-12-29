package codex

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/rpc"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/prompts"
	"github.com/nednella/orchestrator/internal/thread"
)

// ask is a request of codex's that waits for a yes or a no.
type ask struct {
	request json.RawMessage
	// by is the agent that asks.
	by *subagent
	// about is the chat's id of the call it is for, or the turn's when the chat shows no such call.
	about string
	tool  string
	input json.RawMessage
	// edits is set when it is for a change of files, and unasked for a command that every thread may run without asking.
	edits, unasked bool
	// notes are what the owner must know beside the call to answer, and reason is why codex says it asks.
	notes  []string
	reason string
	// questions is set when it asks the owner something, which nothing but their answers can say yes to.
	questions []question

	yes, no any
}

func (a *ask) ApprovalID() string { return agent.ApprovalID(a.request, a.about) }

var (
	accept  = map[string]any{"decision": "accept"}
	decline = map[string]any{"decision": "decline"}

	acceptCall  = map[string]any{"action": "accept", "content": struct{}{}}
	declineCall = map[string]any{"action": "decline", "content": nil}
)

// asked answers a request of codex's, or has the owner do so. One that cannot be read as an approval of a known kind, for
// a turn of this thread's or of a subagent's that goes on, gets a no at every access: nobody could say what a yes would
// let run.
func (c *connection) asked(r rpc.Request, by *subagent) {
	var of struct {
		Thread string `json:"threadId"`
		Turn   string `json:"turnId"`
	}
	_ = json.Unmarshal(r.Params, &of)
	// The owner sees codex's words without the thread's token. An answer that repeats them does so as codex wrote them.
	params := c.hidden(r.Params)
	a := &ask{request: r.ID, by: by}
	var err error
	switch r.Method {
	case "item/commandExecution/requestApproval":
		a.yes, a.no = accept, decline
		err = c.readCommand(a, params)
	case "item/fileChange/requestApproval":
		a.yes, a.no = accept, decline
		err = c.readChange(a, params)
	case "item/permissions/requestApproval":
		a.no = grant(nil)
		err = c.readPermissions(a, params, r.Params)
	case "mcpServer/elicitation/request":
		a.yes, a.no = acceptCall, declineCall
		err = c.readServerCall(a, params)
	case "item/tool/requestUserInput":
		a.no = c.answersTo(nil, nil)
		err = c.readQuestions(a, r.Params)
	default:
		c.rpc.RefuseUnknown(r)
		return
	}
	if by == nil && of.Thread != c.thread || !c.runs(by, of.Turn) || by == nil && c.turn.stopping {
		err = errors.New("it is for no turn that runs")
	}
	if err != nil {
		c.logf("%s of codex is refused: %v", r.Method, err)
		c.rpc.Reply(r.ID, a.no)
		return
	}
	a.about = cmp.Or(a.about, of.Turn)
	switch {
	case a.questions == nil && (c.access == thread.Full || a.unasked):
		c.rpc.Reply(r.ID, a.yes)
	case a.edits && c.access != thread.Supervised:
		c.deny(a, prompts.ReadRefused())
	default:
		if a.questions != nil {
			// Codex tells of no item for its questions.
			call := &call{use: use{a.about, a.tool, a.input}, by: by, item: a.about}
			c.calls = append(c.calls, call)
			c.tell(by, chat.Event{Kind: chat.KindToolUse, ID: call.id, Tool: call.tool, Input: call.input})
		}
		c.asks = append(c.asks, a)
		c.tell(by, chat.Event{Kind: chat.KindApproval, ID: a.ApprovalID(), Parent: a.about, Tool: a.tool, Input: a.input, Notes: a.notes, Text: cut(oneLine(a.reason), maxReason)})
	}
}

func (c *connection) readCommand(a *ask, params json.RawMessage) error {
	var p struct {
		Kind        string          `json:"kind"`
		Item        string          `json:"itemId"`
		Reason      string          `json:"reason"`
		Command     string          `json:"command"`
		Dir         string          `json:"cwd"`
		Network     json.RawMessage `json:"networkApprovalContext"`
		Permissions json.RawMessage `json:"additionalPermissions"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return err
	}
	if p.Command == "" || isSet(p.Network) {
		return errors.New("it names no command")
	}
	switch {
	case p.Kind == "writeStdin":
		a.notes = append(a.notes, "Types into a command that already runs, with the rights that command has")
	case p.Kind != "command":
		return fmt.Errorf("orchestrator does not know the kind %q", p.Kind)
	case isSet(p.Permissions):
		a.notes = append(a.notes, "Runs with more rights than the sandbox gives: "+quotedAll(p.Permissions))
	default:
		a.notes = append(a.notes, "Runs outside the sandbox")
		command, ok := inShell(p.Command)
		a.unasked = ok && c.start.Launch.RunsUnasked(command)
	}
	if p.Dir != c.start.Dir {
		a.notes = append(a.notes, "Runs in "+quoted(p.Dir))
	}
	command := p.Command
	if inner, ok := inShell(command); ok {
		command = inner
	}
	for _, call := range c.callsOf(a.by, p.Item) {
		a.about = call.id
	}
	a.tool, a.input, a.reason = "Bash", encode(map[string]any{"command": command}), p.Reason
	return nil
}

// readChange takes the files from the call that the ask is for: the ask names none.
func (c *connection) readChange(a *ask, params json.RawMessage) error {
	var p struct {
		Item   string `json:"itemId"`
		Reason string `json:"reason"`
		Root   string `json:"grantRoot"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return err
	}
	calls := c.callsOf(a.by, p.Item)
	if len(calls) == 0 || len(calls[0].changes) == 0 {
		return errors.New("codex did not tell the files")
	}
	if p.Root != "" {
		return errors.New("it is for a whole folder")
	}
	tool, input := changesInput(calls[0].changes)
	a.about, a.edits = calls[0].id, true
	a.tool, a.input, a.reason = tool, encode(input), p.Reason
	return nil
}

// rightsAsk is an ask for more permissions, which are kept as codex wrote them.
type rightsAsk struct {
	Item        string                     `json:"itemId"`
	Reason      string                     `json:"reason"`
	Dir         string                     `json:"cwd"`
	Permissions map[string]json.RawMessage `json:"permissions"`
}

func readRights(params json.RawMessage) (p rightsAsk, err error) {
	err = json.Unmarshal(params, &p)
	maps.DeleteFunc(p.Permissions, func(_ string, asked json.RawMessage) bool { return !isSet(asked) })
	return p, err
}

// readPermissions shows the permissions of params, and a yes gives those of whole, which are the ones codex asked for.
func (c *connection) readPermissions(a *ask, params, whole json.RawMessage) error {
	p, err := readRights(params)
	if err != nil {
		return err
	}
	asked, err := readRights(whole)
	if err != nil {
		return err
	}
	a.about, a.yes = p.Item, grant(asked.Permissions)
	a.tool, a.input, a.reason = "request_permissions", encode(map[string]any{"permissions": p.Permissions}), p.Reason
	a.notes = []string{"Holds until this turn ends"}
	if a.by != nil {
		a.notes = []string{"Holds until the turn of this subagent ends"}
	}
	if p.Dir != c.start.Dir {
		a.notes = append(a.notes, "Asked for in "+quoted(p.Dir))
	}
	return nil
}

// grant gives permissions until the turn ends.
func grant(permissions map[string]json.RawMessage) any {
	if permissions == nil {
		permissions = map[string]json.RawMessage{}
	}
	return map[string]any{"permissions": permissions, "scope": "turn"}
}

// readServerCall reads the ask for a call of an MCP server's tool. Codex says itself which server asks. A server may also
// ask for something of its own, which no approval shows.
func (c *connection) readServerCall(a *ask, params json.RawMessage) error {
	var p struct {
		Server string `json:"serverName"`
		Meta   struct {
			Kind  string          `json:"codex_approval_kind"`
			Tool  string          `json:"tool_name"`
			Input json.RawMessage `json:"tool_params"`
		} `json:"_meta"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return err
	}
	if p.Meta.Kind != "mcp_tool_call" || p.Meta.Tool == "" {
		return fmt.Errorf("the MCP server %s asks for something other than a call of its tool", p.Server)
	}
	a.tool, a.input = c.serverTool(p.Server, p.Meta.Tool), p.Meta.Input
	if !isSet(a.input) {
		a.input = encode(struct{}{})
	}
	for _, call := range c.calls {
		if call.by == a.by && call.tool == a.tool && sameInput(call.input, a.input) && !slices.ContainsFunc(c.asks, func(o *ask) bool { return o.about == call.id }) {
			a.about = call.id
			break
		}
	}
	return nil
}

func sameInput(a, b json.RawMessage) bool {
	var x, y map[string]any
	_ = json.Unmarshal(a, &x)
	_ = json.Unmarshal(b, &y)
	return len(x) == 0 && len(y) == 0 || reflect.DeepEqual(x, y)
}

// isSet reports whether codex gave v, which it may also leave out or send as null.
func isSet(v json.RawMessage) bool { return len(v) > 0 && string(v) != "null" }

// maxReason is how many characters of codex's reason the owner sees, so that it never pushes the call out of sight.
const maxReason = 300

// oneLine is text with nothing in it that starts a line or changes how the text beside it reads.
func oneLine(text string) string {
	return strings.Join(strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.In(r, unicode.Cc, unicode.Cf) }), " ")
}

// maxPath is how many characters of a path a note shows.
const maxPath = 100

// quoted is a path for a note. Codex names it, and nothing in it may pass for words of orchestrator's. A long one keeps
// its start and its end.
func quoted(path string) string {
	if runes := []rune(path); len(runes) > maxPath {
		path = string(runes[:maxPath/2]) + "…" + string(runes[len(runes)-maxPath/2:])
	}
	return strconv.Quote(path)
}

var jsonString = regexp.MustCompile(`"(\\.|[^"\\])*"`)

// quotedAll is JSON of codex's for a note, with each string in it as quoted shows a path.
func quotedAll(written json.RawMessage) string {
	return jsonString.ReplaceAllStringFunc(string(written), func(s string) string {
		var text string
		_ = json.Unmarshal([]byte(s), &text)
		return quoted(text)
	})
}

func cut(text string, most int) string {
	if runes := []rune(text); len(runes) > most {
		return string(runes[:most]) + "…"
	}
	return text
}

func (c *connection) Allow(id string, input json.RawMessage) error {
	return c.rpc.Do(func() {
		a, ok := c.asks.Take(id)
		if !ok {
			return
		}
		if a.questions != nil {
			a.yes = c.answersTo(a.questions, input)
			c.finishQuestions(a, "Answered", false)
		}
		c.rpc.Reply(a.request, a.yes)
	})
}

func (c *connection) Deny(id, reason string) error {
	return c.rpc.Do(func() {
		if a, ok := c.asks.Take(id); ok {
			if a.questions != nil {
				c.finishQuestions(a, "Not answered", true)
			}
			c.deny(a, reason)
		}
	})
}

// finishQuestions gives the call of the questions its result, which codex tells of as little as of the call.
func (c *connection) finishQuestions(a *ask, text string, failed bool) {
	for _, call := range c.callsOf(a.by, a.about) {
		c.finish(call, text, failed)
	}
}

// deny says no, which takes no reason: the reason goes into the turn as a message of its own. One message of the owner's
// denies all that waits, and codex gets its text once.
func (c *connection) deny(a *ask, reason string) {
	if a.by != nil {
		c.denySubagent(a, reason)
		return
	}
	c.rpc.Reply(a.request, a.no)
	reasons := c.reasons()
	if reason == "" || slices.ContainsFunc(c.waiting[:reasons], func(m *message) bool { return m.input[0].Text == reason }) {
		return
	}
	c.waiting = slices.Insert(c.waiting, reasons, &message{id: rand.Text(), input: []userInput{{Type: "text", Text: reason}}, reason: true})
	c.flush()
}

// reasons counts the reasons of denials that codex has not taken in, which come before the host's messages.
func (c *connection) reasons() int {
	n := slices.IndexFunc(c.waiting, func(m *message) bool { return !m.reason })
	if n < 0 {
		return len(c.waiting)
	}
	return n
}

// withdraw ends the wait on the owner for the asks that match. Codex has ended them itself and takes no answer.
func (c *connection) withdraw(match func(*ask) bool) {
	c.asks.Withdraw(c.host, match, func(*ask) {})
}

func (c *connection) resolved(params json.RawMessage) {
	var p struct {
		Request json.RawMessage `json:"requestId"`
	}
	_ = json.Unmarshal(params, &p)
	c.withdraw(func(a *ask) bool { return string(a.request) == string(p.Request) })
}
