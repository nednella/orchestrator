package codex

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// use is one tool call by the names the chat knows.
type use struct {
	id, tool string
	input    json.RawMessage
}

// uses are the calls that i is: one for most items, and one for each file of a change. A tool that the chat has no name
// for keeps codex's.
func (c *connection) uses(i item) []use {
	one := func(tool string, input any) []use { return []use{{i.ID, tool, encode(input)}} }
	switch i.Type {
	case "commandExecution":
		return one("Bash", map[string]string{"command": commandOf(i.Command)})
	case "fileChange":
		var uses []use
		for n, change := range i.Changes {
			tool, input := change.use()
			uses = append(uses, use{i.ID + "#" + strconv.Itoa(n+1), tool, encode(input)})
		}
		return uses
	case "webSearch":
		if i.Action != nil && i.Action.URL != "" {
			return one("WebFetch", map[string]string{"url": i.Action.URL, "prompt": i.Action.Pattern})
		}
		return one("WebSearch", map[string]string{"query": i.query()})
	case "imageView":
		return one("Read", map[string]string{"file_path": i.Path})
	case "mcpToolCall":
		return []use{{i.ID, c.serverTool(i.Server, i.Tool), i.Arguments}}
	case activityItem:
		return one(i.activityUse())
	case "collabAgentToolCall":
		return one(i.Tool+"_agent", struct{}{})
	}
	rest := map[string]json.RawMessage{}
	_ = json.Unmarshal(i.raw, &rest)
	for key, value := range rest {
		if slices.Contains([]string{"type", "id", "status", "startedAtMs", "completedAtMs"}, key) || string(value) == "null" {
			delete(rest, key)
		}
	}
	return one(i.Type, rest)
}

// activityUse is what an agent did to a subagent. Codex keeps the task and the messages it gave to itself.
func (i item) activityUse() (tool string, input any) {
	name := (&subagent{path: i.AgentPath}).name()
	switch i.Activity {
	case wasStarted:
		input := map[string]string{"description": name}
		if i.Model != "" {
			input["model"] = modelPrefix + i.Model
		}
		return "Agent", input
	case wasStopped:
		return "interrupt_agent", map[string]string{"to": name}
	}
	return "message_agent", map[string]string{"to": name}
}

type webAction struct {
	Query   string   `json:"query"`
	Queries []string `json:"queries"`
	URL     string   `json:"url"`
	Pattern string   `json:"pattern"`
}

func (i item) query() string {
	if i.Query != "" || i.Action == nil {
		return i.Query
	}
	if i.Action.Query != "" {
		return i.Action.Query
	}
	return strings.Join(i.Action.Queries, ", ")
}

// change is what a fileChange does to one file. Diff is the whole content of a file it adds or deletes, and the hunks of
// a unified diff for one it updates.
type change struct {
	Path string `json:"path"`
	Kind struct {
		Type string `json:"type"`
		Move string `json:"move_path"`
	} `json:"kind"`
	Diff string `json:"diff"`
}

// edit is a part of a file that changes. Path is set in an edit of more than one file.
type edit struct {
	Path string `json:"file_path,omitempty"`
	Old  string `json:"old_string"`
	New  string `json:"new_string"`
}

func (c change) use() (tool string, input map[string]any) {
	switch c.Kind.Type {
	case "add":
		return "Write", map[string]any{"file_path": c.Path, "content": c.Diff}
	case "delete":
		return "Delete", map[string]any{"file_path": c.Path}
	}
	edits, path := c.edits(), c.Path
	if c.Kind.Move != "" {
		if len(edits) == 0 {
			return "Move", map[string]any{"file_path": c.Path, "to": c.Kind.Move}
		}
		path = c.Kind.Move
	}
	if len(edits) == 1 {
		return "Edit", map[string]any{"file_path": path, "old_string": edits[0].Old, "new_string": edits[0].New}
	}
	return "MultiEdit", map[string]any{"file_path": path, "edits": edits}
}

// changesInput is the one call that shows all of changes: the call of a lone change, unless it also moves its file, or an
// edit of every file.
func changesInput(changes []change) (tool string, input map[string]any) {
	if len(changes) == 1 && changes[0].Kind.Move == "" {
		return changes[0].use()
	}
	var paths []string
	edits := []edit{}
	for _, c := range changes {
		path, parts := c.Path, []edit{}
		switch {
		case c.Kind.Type == "add":
			parts = append(parts, edit{New: c.Diff})
		case c.Kind.Type == "delete":
			path += " (deleted)"
			parts = append(parts, edit{Old: c.Diff})
		default:
			parts = c.edits()
		}
		if c.Kind.Move != "" {
			path += " → " + c.Kind.Move
		}
		if len(parts) == 0 {
			parts = append(parts, edit{})
		}
		for _, part := range parts {
			part.Path = path
			edits = append(edits, part)
		}
		paths = append(paths, path)
	}
	return "MultiEdit", map[string]any{"file_path": strings.Join(paths, ", "), "edits": edits}
}

// edits are the changed places of a change that updates its file. Codex writes where the file went after the last one.
func (c change) edits() []edit {
	return editsOf(strings.TrimSuffix(c.Diff, "\n\nMoved to: "+c.Kind.Move))
}

// editsOf are the changed places of a unified diff that has no file header, without the lines around them.
func editsOf(diff string) []edit {
	edits := []edit{}
	inHunk := false
	// text is the one that the line before is in, nil when that line did not change.
	var text *string
	for line := range strings.SplitAfterSeq(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "@@"):
			inHunk, text = true, nil
		case line == "" || !inHunk:
		case line[0] == '-' || line[0] == '+':
			if text == nil {
				edits = append(edits, edit{})
			}
			e := &edits[len(edits)-1]
			text = &e.Old
			if line[0] == '+' {
				text = &e.New
			}
			*text += line[1:]
		case line[0] == '\\':
			// "\ No newline at end of file" is of the line before it.
			if text != nil {
				*text = strings.TrimSuffix(*text, "\n")
			}
		default:
			text = nil
		}
	}
	return edits
}

const orchestratorPrefix = "mcp__orchestrator__"

// serverTool is the chat's name of the tool of an MCP server. The host runs the orchestrator server's tools without
// asking, so no server that only has its name gets one that reads as one of them.
func (c *connection) serverTool(server, tool string) string {
	if server != "" && server == c.server.Name {
		return orchestratorPrefix + tool
	}
	name := "mcp__" + server + "__" + tool
	if strings.HasPrefix(name, orchestratorPrefix) {
		return strings.Replace(name, "mcp__", "mcp_", 1)
	}
	return name
}

// inShell is the command of a line that is exactly /bin/zsh -c <command>, as codex runs one that names no shell. Only what
// it gives may count as a command that runs without asking: any other shell may be a program of the model's own.
func inShell(line string) (command string, ok bool) {
	word, ok := strings.CutPrefix(line, "/bin/zsh -c ")
	if !ok {
		return "", false
	}
	return unquote(word)
}

// commandOf is the command that codex gives its shell, as <shell> -c <command>, or all of line when it is not of that
// form.
func commandOf(line string) string {
	shell, rest, _ := strings.Cut(line, " ")
	flag, word, _ := strings.Cut(rest, " ")
	if !slices.Contains([]string{"zsh", "bash", "sh"}, filepath.Base(shell)) || flag != "-c" && flag != "-lc" {
		return line
	}
	if command, ok := unquote(word); ok {
		return command
	}
	return line
}

// unquote reads word as a POSIX shell does, and reports false when it is not exactly one word with nothing in it for the
// shell to expand.
func unquote(word string) (string, bool) {
	var out strings.Builder
	for rest := word; rest != ""; {
		switch rest[0] {
		case '\'':
			quoted, after, closed := strings.Cut(rest[1:], "'")
			if !closed {
				return "", false
			}
			out.WriteString(quoted)
			rest = after
		case '"':
			i := 1
			for ; i < len(rest) && rest[i] != '"'; i++ {
				switch {
				case rest[i] == '\\' && i+1 < len(rest) && strings.IndexByte("$`\"\\", rest[i+1]) >= 0:
					i++
				case rest[i] == '$' || rest[i] == '`':
					return "", false
				}
				out.WriteByte(rest[i])
			}
			if i >= len(rest) {
				return "", false
			}
			rest = rest[i+1:]
		default:
			if strings.IndexByte(" \t\n\\$`|&;<>()*?[]{}#~!", rest[0]) >= 0 {
				return "", false
			}
			out.WriteByte(rest[0])
			rest = rest[1:]
		}
	}
	return out.String(), word != ""
}

// encode is v as JSON: v is made of strings, numbers and JSON that codex sent, which always encode.
func encode(v any) json.RawMessage {
	data, _ := json.Marshal(v)
	return data
}
