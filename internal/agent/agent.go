package agent

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/nednella/orchestrator/internal/thread"
	"github.com/nednella/orchestrator/internal/usage"
)

// Launch is what a thread is started with besides its name. An empty field leaves the choice to the agent.
// Fast says the agent runs in its faster mode, for a model that has one. Resume is a conversation to continue. ForkAt is the message of that conversation a new conversation forks at: it
// continues the conversation up to there under a new id. Access is what the agent may do without asking. Prompt is
// the text orchestrator adds to the agent's system prompt. ForkNote is the part of Prompt that tells a fork it is one, for
// an agent whose conversations keep the prompt they began with: a forked one never held it. Browser says the thread drives its browser tab with
// agent-browser. TmpDir is the thread's own temp folder. MCPConfig is the file that starts the orchestrator tools' server
// with the thread's token, "" for none. ShellFile is a script the agent's shell runs before each command, "" for none.
type Launch struct {
	Model     string        `json:"model,omitempty"`
	Effort    string        `json:"effort,omitempty"`
	Resume    string        `json:"resume,omitempty"`
	ForkAt    string        `json:"forkAt,omitempty"`
	Fast      bool          `json:"fast,omitempty"`
	Access    thread.Access `json:"access,omitempty"`
	Browser   bool          `json:"browser,omitempty"`
	Prompt    string        `json:"prompt,omitempty"`
	ForkNote  string        `json:"forkNote,omitempty"`
	TmpDir    string        `json:"tmpDir,omitempty"`
	MCPConfig string        `json:"mcpConfig,omitempty"`
	ShellFile string        `json:"shellFile,omitempty"`
}

// ReadLaunch reads the launch file at path, a Launch as JSON. A field it does not know is an error, so no choice of the
// owner's is lost unseen.
func ReadLaunch(path string) (Launch, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Launch{}, err
	}
	var l Launch
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&l); err != nil {
		return Launch{}, fmt.Errorf("launch file %s: %w", path, err)
	}
	return l, nil
}

// ThreadCommands are the commands every thread may run without asking, at every access: the ones that file an issue for
// the owner's queue or plan one in it.
var ThreadCommands = []string{"gh issue create", "gh issue comment", "gh issue edit"}

// BrowserCommand drives the thread's browser tab. A thread with a browser may run it without asking.
const BrowserCommand = "agent-browser"

// Provider is one agent CLI as orchestrator runs it: the command and environment a thread starts with, and the way its
// transcripts are read.
type Provider interface {
	Connector
	Command(l Launch) []string
	// Env is what the agent needs in its environment besides what every thread gets.
	Env(l Launch) []string
	// AskTool is the tool the agent asks the owner a question with.
	AskTool() string
	// Fill sets the model and effort l leaves empty to what the agent's own settings for dir choose.
	Fill(dir string, l Launch) Launch
	// Models are the models the model menu offers, in its order. An agent may have to ask its command for them: it returns
	// once ctx ends, and with an error when it could not read them, since an empty list says that it has none. Every agent but the default one starts its models' ids with its name and "/", since two agents may have
	// a model of one name. ValidModel, Fill and Usage take and give the same ids.
	Models(ctx context.Context) ([]Model, error)
	// ValidModel reports a model or effort the agent would not accept; an empty value is accepted. It may take a model that
	// Models leaves out, and it never waits on the agent: while the agent's models are not known it takes any well-formed
	// value, and the agent itself refuses a wrong one at its start.
	ValidModel(model, effort string) error
	// FastSettings and EffortSettings are what Connection.SetOptions gives a running agent to turn its faster mode on or
	// off and to change its effort.
	FastSettings(on bool) map[string]any
	EffortSettings(effort string) map[string]any
	// Prepare makes what the agent needs before it starts and its command line cannot carry; nothing for most.
	Prepare(l Launch) error
	// Transcript is the file the agent writes the conversation to, for an agent started in the folder origin; "" when
	// it cannot say.
	Transcript(origin, conversation string) string
	// TranscriptEffort is what the agent's transcripts call the effort of a thread that runs at effort.
	TranscriptEffort(effort string) string
	// Limits are the limits of the agent's plan, asked with no thread and no tokens spent. It ends within 20 s, and fails
	// with an *Unsupported when this version of the agent does not tell them. dir is a folder for the call alone, which
	// it may empty.
	Limits(ctx context.Context, dir string) ([]Window, error)
	// Usage reads what the agent's transcripts say it used after the mark's time, from the mark's offsets. It is nil for
	// an agent that keeps no transcript, which sends a usage event for each model call.
	Usage(from usage.Mark) usage.Reader
}

// Model is a model an agent takes. Name is what the model menu calls it, and Short what a label beside the agent's mark
// does. Full is the id the agent's settings and transcripts name it by, which is ID unless ID is an alias. Efforts are
// the ones it takes, weakest first.
type Model struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Short   string   `json:"short"`
	Full    string   `json:"full"`
	Efforts []Effort `json:"efforts"`
	Fast    bool     `json:"fast"` // whether it has the agent's faster mode
}

// Effort is a reasoning effort and what the owner sees it called.
type Effort struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// argument keeps a value from being read as a flag when it reaches the agent's command line.
var argument = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/\[\]-]*$`)

// CheckModel reports a model that models leave out, or an effort the model does not take; with no model, an effort
// that none of them takes, named in the order the models give them. An empty value passes. No models are a list that is
// not known: any well-formed value passes.
func CheckModel(agent string, models []Model, model, effort string) error {
	if model != "" && !argument.MatchString(model) {
		return fmt.Errorf("model %q is not a model name", model)
	}
	if len(models) == 0 {
		if effort != "" && !argument.MatchString(effort) {
			return fmt.Errorf("effort %q is not an effort name", effort)
		}
		return nil
	}
	var efforts []string
	if model == "" {
		for _, m := range models {
			at := 0
			for _, e := range m.Efforts {
				if i := slices.Index(efforts, e.ID); i >= 0 {
					at = i + 1
					continue
				}
				efforts = slices.Insert(efforts, at, e.ID)
				at++
			}
		}
	} else {
		i := slices.IndexFunc(models, func(m Model) bool { return m.ID == model })
		if i < 0 {
			return fmt.Errorf("%s has no model %q", agent, model)
		}
		for _, e := range models[i].Efforts {
			efforts = append(efforts, e.ID)
		}
	}
	switch {
	case effort == "" || slices.Contains(efforts, effort):
		return nil
	case len(efforts) == 0:
		return fmt.Errorf("%s has no levels of effort, so it does not take %q", cmp.Or(model, agent), effort)
	}
	return fmt.Errorf("%s takes an effort of %s, not %q", cmp.Or(model, agent), strings.Join(efforts, ", "), effort)
}
