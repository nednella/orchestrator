package chat

import (
	"encoding/json"
	"slices"
	"strings"
)

// The tools whose approval is a plan or a question to the user, by the name that every agent's package gives them.
const (
	planTool     = "ExitPlanMode"
	questionTool = "AskUserQuestion"
)

// toolInput is what a chat reads of the input of any tool.
type toolInput struct {
	Command   string     `json:"command"`
	FilePath  string     `json:"file_path"`
	Path      string     `json:"path"`
	Pattern   string     `json:"pattern"`
	URL       string     `json:"url"`
	Plan      string     `json:"plan"`
	Questions []question `json:"questions"`
}

type question struct {
	Question string `json:"question"`
	Secret   bool   `json:"isSecret"`
	Options  []struct {
		Label string `json:"label"`
	} `json:"options"`
}

// ToolSummary is what a call of tool with input would do, in one line: a question's first question, a plan's first
// line, else the command, path, pattern or URL it acts on; "" when the input has none of them.
func ToolSummary(tool string, input json.RawMessage) string {
	var in toolInput
	_ = json.Unmarshal(input, &in)
	switch tool {
	case questionTool:
		if len(in.Questions) > 0 {
			return in.Questions[0].Question
		}
		return ""
	case planTool:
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

// WithoutSecrets is the input given to allow the call asked, with no answer to a question marked as secret.
func WithoutSecrets(asked, given json.RawMessage) json.RawMessage {
	var in toolInput
	_ = json.Unmarshal(asked, &in)
	if !slices.ContainsFunc(in.Questions, func(q question) bool { return q.Secret }) {
		return given
	}
	var answered struct {
		Answers map[string]string `json:"answers"`
	}
	_ = json.Unmarshal(given, &answered)
	for _, q := range in.Questions {
		if _, ok := answered.Answers[q.Question]; ok && q.Secret {
			answered.Answers[q.Question] = "(secret)"
		}
	}
	// What else is given beside the answers may quote one.
	kept, _ := json.Marshal(answered)
	return kept
}
