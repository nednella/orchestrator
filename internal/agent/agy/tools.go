package agy

import (
	"encoding/json"
	"strings"
)

// The agy tools the connection does more with than name them.
const (
	commandTool  = "run_command"
	editTool     = "edit_file"
	writeTool    = "write_file"
	subagentTool = "invoke_subagent"
	questionTool = "ask_question"
	mcpTool      = "call_mcp_tool"
)

// summaryField is an argument agy adds to those of a tool: what the call is for.
const summaryField = "toolSummary"

// input is the input of a tool call, by argument.
type input map[string]json.RawMessage

func readInput(raw json.RawMessage) input {
	in := input{}
	_ = json.Unmarshal(raw, &in)
	return in
}

// text is the argument key when it is a string.
func (in input) text(key string) string {
	var s string
	_ = json.Unmarshal(in[key], &s)
	return s
}

func (in input) number(key string) int {
	var n int
	_ = json.Unmarshal(in[key], &n)
	return n
}

// translate gives a call of agy's the tool name and the input the chat knows. A tool it does not know keeps its own.
func (c *connection) translate(name string, in input) (string, json.RawMessage) {
	switch name {
	case commandTool:
		return "Bash", encode(map[string]any{"command": in.text("CommandLine"), "description": in.text(summaryField)})
	case "read_file":
		read := map[string]any{"file_path": in.text("Path")}
		if start := in.number("StartLine"); start > 0 {
			read["offset"] = start
			if end := in.number("EndLine"); end >= start {
				read["limit"] = end - start + 1
			}
		}
		return "Read", encode(read)
	case writeTool:
		return "Write", encode(map[string]any{"file_path": in.text("Path"), "content": in.text("Content")})
	case editTool:
		return translateEdit(in)
	case "search_web":
		return "WebSearch", encode(map[string]any{"query": in.text("query")})
	case subagentTool:
		return "Agent", encode(map[string]any{
			"description": in.text("Role"), "subagent_type": in.text("TypeName"), "prompt": in.text("Prompt"), "model": in.text("Model"),
		})
	case mcpTool:
		return c.serverTool(in.text("ServerName"), in.text("ToolName"), name), in["Arguments"]
	}
	rest := input{}
	for key, value := range in {
		if key != summaryField {
			rest[key] = value
		}
	}
	return c.mcpName(name), encode(rest)
}

type edit struct {
	Old string `json:"old_string"`
	New string `json:"new_string"`
}

func translateEdit(in input) (string, json.RawMessage) {
	var several []struct{ Target, Replacement string }
	if json.Unmarshal(in["Edits"], &several) != nil || len(several) == 0 {
		return "Edit", encode(map[string]any{"file_path": in.text("Path"), "old_string": in.text("Target"), "new_string": in.text("Replacement")})
	}
	edits := []edit{}
	for _, e := range several {
		edits = append(edits, edit{e.Target, e.Replacement})
	}
	return "MultiEdit", encode(map[string]any{"file_path": in.text("Path"), "edits": edits})
}

// mcpName is the chat's name of a tool that agy calls mcp_<server>_<tool>, and any other name as it is.
func (c *connection) mcpName(name string) string {
	if c.server != "" {
		if tool, ok := strings.CutPrefix(name, "mcp_"+c.server+"_"); ok {
			return toolPrefix + tool
		}
	}
	rest, ok := strings.CutPrefix(name, "mcp_")
	server, tool, found := strings.Cut(rest, "_")
	if !ok || !found {
		return name
	}
	return c.serverTool(server, tool, name)
}

// serverTool is the chat's name of the tool of server, which agy calls name. The host runs the orchestrator server's
// tools without asking, so no other tool gets a name that reads as one of them.
func (c *connection) serverTool(server, tool, name string) string {
	if c.server != "" && server == c.server {
		return toolPrefix + tool
	}
	shown := "mcp__" + server + "__" + tool
	if server == "" || tool == "" {
		shown = name
	}
	if strings.HasPrefix(shown, toolPrefix) {
		return strings.Replace(shown, "mcp__", "mcp_", 1)
	}
	return shown
}

// encode is v as JSON: v is made of strings, numbers and JSON that agy sent, which always encode.
func encode(v any) json.RawMessage {
	data, _ := json.Marshal(v)
	return data
}
