package chat

import (
	"encoding/json"
	"strings"
)

// ToolSummary is what a call of tool with input would do, in one line: a question's first question, a plan's first
// line, else the command, path, pattern or URL it acts on; "" when the input has none of them.
func ToolSummary(tool string, input json.RawMessage) string {
	var in struct {
		Command   string `json:"command"`
		FilePath  string `json:"file_path"`
		Path      string `json:"path"`
		Pattern   string `json:"pattern"`
		URL       string `json:"url"`
		Plan      string `json:"plan"`
		Questions []struct {
			Question string `json:"question"`
		} `json:"questions"`
	}
	_ = json.Unmarshal(input, &in)
	switch tool {
	case "AskUserQuestion":
		if len(in.Questions) > 0 {
			return in.Questions[0].Question
		}
		return ""
	case "ExitPlanMode":
		return firstLine(in.Plan)
	}
	for _, s := range []string{in.Command, in.FilePath, in.Path, in.Pattern, in.URL} {
		if s != "" {
			return firstLine(s)
		}
	}
	return ""
}

func firstLine(s string) string {
	for line := range strings.Lines(s) {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}
