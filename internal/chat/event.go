package chat

import (
	"cmp"
	"encoding/json"
	"slices"
)

type Kind string

const (
	// KindStart is a host starting a run of Claude, the first event it logs for that run: the events before it are an
	// earlier run's, also when that run's host died before it logged its exit. A start with Text is the same run's Claude
	// started again without the flag Text names, which it did not know.
	KindStart      Kind = "start"
	KindInit       Kind = "init"
	KindUser       Kind = "user"
	KindDelta      Kind = "delta"
	KindMessage    Kind = "message"
	KindToolUse    Kind = "tool_use"
	KindToolResult Kind = "tool_result"
	KindApproval   Kind = "approval"
	KindAnswer     Kind = "answer"
	KindTurnEnd    Kind = "turn_end"
	KindDraft      Kind = "draft"
	KindQueued     Kind = "queued"
	KindInterrupt  Kind = "interrupt"
	KindCommands   Kind = "commands"
	// KindCompact is Claude compacting the conversation: a resume cannot reach a message from before it.
	KindCompact Kind = "compact"
	// KindThinking is a thinking block starting, with no Text, or a piece of its text as it streams; it is never logged.
	KindThinking Kind = "thinking"
	// KindThought is a thinking block that has ended, with its whole text.
	KindThought Kind = "thought"
	// KindUnsent is a message that will not reach Claude: a queued one the host dropped because Claude no longer holds it,
	// or, with Error, one sent before Claude's first line to a Claude that then failed and was not started again.
	KindUnsent Kind = "unsent"
	// KindMode is the agent's permission mode, in Text by the words of ModeOf, once it changes: at the owner's ask, or by Claude itself, as when
	// the owner approves its plan.
	KindMode Kind = "mode"
	// KindTaskStart is a task Claude runs in the background starting, beside its turn and outliving it: Parent is the tool
	// call that started it, ID Claude's id for it, Tool its kind (TaskAgent for a subagent, TaskShell for a shell, or
	// another), Text what it does, and Agent the Agent call of the subagent that started it, "" for the thread's own
	// Claude. Parse gives that subagent by Claude's id for it, which the host turns into its Agent call.
	KindTaskStart Kind = "task_start"
	// KindTaskEnd is a task Claude ran beside its turn ending, as a subagent or a shell in the background: Parent is the
	// tool call that started it, Text its report, Error set when it failed or was stopped, and Stop TaskStopped when it
	// was stopped. A subagent in the background outlives its call's result and the turn that made it, so only this says
	// that it is done.
	KindTaskEnd Kind = "task_end"
	// KindRewind is Claude's conversation taken back to before the user's message ID: the chat drops that message and
	// everything after it, up to the rewind. Conversation is the one the agent goes on under.
	KindRewind Kind = "rewind"
	KindExit   Kind = "exit"
	// KindTasks is the whole list of the tasks Claude runs in the background, which Claude sends at each change: Input
	// is a list of ListedTask. It corrects the open tasks that the starts and ends say, should one of those be missed.
	KindTasks Kind = "tasks"
	// KindCancel is Claude withdrawing the approval it asked for under ID, as it does at an interrupt: it no longer
	// waits on an answer.
	KindCancel Kind = "cancel"
	// KindNote is a note in the chat, in Text, that the chat shows as a notice: of the app's, before the host's first run,
	// or of an agent's connection, as when a command that a stop did not end can still run.
	KindNote Kind = "note"
	// KindRateLimit is Claude telling of a plan limit during a turn: Input is its rate_limit_info, which names the
	// window, its utilization from 0 to 1 and its reset in unix seconds. It is never logged.
	KindRateLimit Kind = "rate_limit"
	// KindUsage is the tokens a model call used, from an agent that keeps no transcript to read them from: Input is a
	// usage.Tokens and Model the model that used them.
	KindUsage Kind = "usage"
)

// The ways the host stops Claude itself, which an exit's Stop names.
const (
	StopSettle  = "settle"  // the thread settled; the exit's Text is ByOwner when the owner put it to sleep
	StopRestart = "restart" // the thread starts again with a new access, which the exit's Text names, or, with no Text, with a new model
)

// ByOwner is the Text of a settle's exit when the owner put the thread to sleep, not the app.
const ByOwner = "owner"

// TaskStopped is the Stop of a task_end for a task that was stopped.
const TaskStopped = "stopped"

// TaskAgent is the kind of a subagent Claude runs as a task, and TaskShell the kind of a shell it runs in the background.
const (
	TaskAgent = "local_agent"
	TaskShell = "local_bash"
)

// ListedTask is one task of a tasks event: Claude's id for it, its kind, and the task id of the subagent that started
// it, "" for the thread's own Claude.
type ListedTask struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Agent string `json:"agent,omitempty"`
}

// Event is one entry of a chat's log. At is unix milliseconds.
type Event struct {
	Seq    int64           `json:"seq"`
	At     int64           `json:"at"`
	Kind   Kind            `json:"kind"`
	ID     string          `json:"id,omitempty"`
	UUID   string          `json:"uuid,omitempty"`
	Parent string          `json:"parent,omitempty"`
	Text   string          `json:"text,omitempty"`
	Tool   string          `json:"tool,omitempty"`
	Input  json.RawMessage `json:"input,omitempty"`
	Error  bool            `json:"error,omitempty"`
	Cost   float64         `json:"cost,omitempty"`
	Files  []string        `json:"files,omitempty"`
	// Stop is set on an exit the host made itself, which is no error: StopSettle, or StopRestart; and on a task_end,
	// TaskStopped.
	Stop string `json:"stop,omitempty"`
	// Quiet is set on a task_end that the agent tells of in no turn of its own, and on the turn_end the host logs once the
	// last subagent of such an agent ends while no turn runs: the work is over, and no turn of the agent's ended there.
	Quiet bool `json:"quiet,omitempty"`
	// Agent is the id of the Agent tool call whose subagent sent the event, asked for the approval or started or ended
	// the task, "" for the thread's own Claude.
	Agent string `json:"agent,omitempty"`
	// From is the thread that sent a user or queued message, or that asked for an interrupt; "" for the owner or the
	// app.
	From string `json:"from,omitempty"`
	// Body is the bare words of a user or queued message that Text frames for Claude, one from a thread or one that
	// carries side chats, or the reason of an answer that denies, and Result marks one that is a child's result.
	Body   string `json:"body,omitempty"`
	Result bool   `json:"result,omitempty"`
	// Notes are, on an approval, what orchestrator tells the owner beside the call, a line each, as that it runs outside the
	// agent's sandbox. Its Text is the agent's own reason for the call, on one line, which vouches for nothing.
	Notes []string `json:"notes,omitempty"`
	// APIError is set on a message that is Claude's report of a failed API call, not a reply: the reason it gives, as
	// authentication_failed when the owner is not signed in.
	APIError string `json:"apiError,omitempty"`
	// Cwd, Origin, Model and Effort are an init's: the folder Claude works in, the folder it started in, which names its
	// transcript's folder, the model it runs, and its effort when the agent's stream says. Its Text is the reason Claude gives for running without fast mode.
	Cwd    string `json:"cwd,omitempty"`
	Origin string `json:"origin,omitempty"`
	// A start's Model is the one the owner changed the thread to with that run.
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	// Provider is a start's: the agent of the run it begins, "" in a log from before orchestrator kept it, which is
	// claude's. ProviderLabel is that agent's name for the owner, so the chat can name an earlier run's agent.
	Provider      string `json:"provider,omitempty"`
	ProviderLabel string `json:"providerLabel,omitempty"`
	// Fresh is set on a start whose run begins a new conversation in a thread that changed its agent: the agent gets the
	// chat before it as text, with its first message.
	Fresh bool `json:"fresh,omitempty"`
	// Copied is set on a start that a fork's log has from its source's: the fork's own host did not run it.
	Copied bool `json:"copied,omitempty"`
	// Conversation is a rewind's: the id of the new conversation the agent goes on under, "" when it keeps its own.
	Conversation string `json:"conversation,omitempty"`
	// Cut is set on a tool_use or tool_result that the app sent to the window with its text cut short; the log keeps the
	// whole of it, and it is never written there.
	Cut bool `json:"cut,omitempty"`
}

// Persisted reports whether the event belongs in the log. A delta or a piece of thinking only feeds the live view, and
// so does a thought with no text, as Claude sends when it does not show its thinking: it only ends the live block.
func (e Event) Persisted() bool {
	switch e.Kind {
	case KindDelta, KindThinking, KindRateLimit:
		return false
	case KindThought:
		return e.Text != ""
	}
	return true
}

// ConversationKinds are the kinds of event that a Conversation folds in.
var ConversationKinds = []Kind{KindUser, KindMessage, KindUnsent, KindRewind}

// Prompt is a message of the user's that the agent's conversation holds, with the words the owner typed as Text. Reply
// is the uuid of the agent's last message before it, "" for none, and Unanswered how many of the user's messages came
// after that reply and got none.
type Prompt struct {
	ID, Text, Reply string
	Unanswered      int
}

// Conversation is what the agent's conversation holds, folded from the chat log. The zero value is an empty one.
type Conversation struct {
	// Prompts are the user's messages, oldest first. One that only denied a tool is not one of them, nor is one that an
	// agent that failed at its start never read; a rewind takes out the message it names and every one after it.
	Prompts    []Prompt
	reply      string
	unanswered int
}

// Holds says whether the conversation holds the user's message id.
func (c *Conversation) Holds(id string) bool {
	return slices.ContainsFunc(c.Prompts, func(p Prompt) bool { return p.ID == id })
}

func (c *Conversation) See(e Event) {
	at := slices.IndexFunc(c.Prompts, func(p Prompt) bool { return p.ID == e.ID })
	switch {
	case e.Kind == KindUser && e.Agent == "":
		if e.Parent == "" && e.ID != "" {
			c.Prompts = append(c.Prompts, Prompt{e.ID, cmp.Or(e.Body, e.Text), c.reply, c.unanswered})
		}
		c.unanswered++
	case e.Kind == KindMessage && e.Agent == "" && e.UUID != "":
		c.reply, c.unanswered = e.UUID, 0
	case e.Kind == KindUnsent && e.Error && at >= 0:
		c.Prompts = slices.Delete(c.Prompts, at, at+1)
		c.unanswered = max(0, c.unanswered-1)
	case e.Kind == KindRewind && at >= 0:
		c.reply, c.unanswered = c.Prompts[at].Reply, c.Prompts[at].Unanswered
		c.Prompts = c.Prompts[:at]
	}
}
