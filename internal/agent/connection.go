package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/thread"
)

// Connector is what a thread's host needs of an agent.
type Connector interface {
	// Name is the agent's key in the registry and its name in the pane's echo, as claude.
	Name() string
	// Label is the agent's name in a sentence for the owner, as Claude.
	Label() string
	// OrchestratorTool is the name of the tool of the orchestrator server that the agent calls tool, "" for any other tool.
	OrchestratorTool(tool string) string
	Capabilities() Capabilities
	// Connect starts the agent and returns without waiting on it. An agent that must be asked things before it takes a
	// message is asked them meanwhile, and the connection holds each Send until then. The end of ctx stops the agent.
	Connect(ctx context.Context, s Start, h Host) (Connection, error)
}

// Capabilities are the features orchestrator has that not every agent can do. The app refuses one its thread's agent
// lacks, and hides it.
type Capabilities struct {
	RewindFiles        bool `json:"rewindFiles"`        // Connection.PreviewRewind and RewindFiles
	RewindConversation bool `json:"rewindConversation"` // Connection.RewindConversation
	Fork               bool `json:"fork"`               // Launch.ForkAt, which side chats need too
	FastMode           bool `json:"fastMode"`           // Launch.Fast and Provider.FastSettings
	SignIn             bool `json:"signIn"`             // the app signs the owner in and out of it, since a headless run cannot
	ReadsUnasked       bool `json:"readsUnasked"`       // a supervised thread runs commands that only read without asking the owner
	// WholeTurns says that a fork also keeps what the agent did after the message it forks at, up to the end of its turn
	// or the next message of the user's.
	WholeTurns bool `json:"-"`
	// TurnsHoldJoined says that a message which joins a turn is part of it, so a fork ends only where the turn does.
	TurnsHoldJoined bool `json:"-"`
	// FullNeedsRestart says that a running agent cannot change to or from Full access, so the thread starts again for it.
	FullNeedsRestart bool `json:"-"`
	// LaunchFile says that the agent's command line cannot carry the Launch, so its host gets it in a file.
	LaunchFile bool `json:"-"`
	// SessionFirst says that the agent opens its session before it takes a message, so a start in the app waits for it.
	SessionFirst bool `json:"-"`
	// KeepsPrompt says that a conversation keeps the system prompt it began with, also when a later run resumes it.
	KeepsPrompt bool `json:"-"`
	// ReportsTasks says that the agent tells of the end of a task of its own that was not stopped in a turn it starts
	// itself. The host ends the work of one that does not once its last subagent ends.
	ReportsTasks bool `json:"-"`
	// ToolLimit is how long the agent lets a call of an orchestrator tool run, 0 when it is longer than any call takes.
	ToolLimit time.Duration `json:"-"`
}

// Start is how a run of an agent starts. Echo is the thread's pane.
type Start struct {
	Dir       string
	Argv, Env []string
	Echo      io.Writer
	// StopGrace is how long the agent has to exit after SIGTERM before it gets SIGKILL.
	StopGrace time.Duration
	// PlanOnly keeps the agent in plan mode: the connection refuses its asks to leave it.
	PlanOnly bool
	// Launch is what the thread starts with, for an agent whose command line cannot carry it; empty for the others.
	Launch Launch
	// Secret is the token of the thread's orchestrator server, which the connector sets for an agent that gets it: what
	// such an agent says of its config may quote it.
	Secret string
}

// Connection is one run of an agent. Its methods may be called from any goroutine, also while Wait runs.
//
// An operation never calls the Host, nor a done, on its caller's goroutine: the caller holds the lock that keeps the
// chat log and the agent's input in one order.
//
// An operation may wait until the agent reads its input, and an agent may read none until its output is read. So nothing
// calls one on the goroutine that reads the output, which is the one the Host is called on.
//
// An operation that takes a done has written its request once it returns, and does not wait on the agent's reply. It
// calls done once: with the reply, or with an error when the agent ends before it replies, also when the request itself was
// written. When the operation returns an error, done is never called.
//
// An operation that takes a ctx waits on the agent's reply until ctx ends.
//
// An operation the agent cannot do, or this version of it, fails with an *Unsupported.
type Connection interface {
	// Wait reads what the agent writes until it exits and returns its exit error. The Host is called only while Wait runs.
	Wait() error
	// Answered reports whether the agent has begun to read its input. A message sent before, to an agent that then
	// exits, never reached it.
	Answered() bool
	// Err is why the agent takes no more input, nil while it does.
	Err() error
	// Send gives the agent a message, also while a turn runs.
	Send(m Message) error
	// Interrupt stops the turn. queued are the messages the agent has not taken in yet: the Host is told which of them
	// the agent dropped.
	Interrupt(queued []string) error
	// Allow lets the tool of the approval id run, with input, which is valid JSON or empty.
	Allow(id string, input json.RawMessage) error
	// Deny refuses the tool of the approval id, for reason.
	Deny(id, reason string) error
	// SetAccess changes what the agent may do without asking.
	SetAccess(a thread.Access, done func(error)) error
	// SetOptions changes settings such as the effort. The keys are the agent's own: its Provider makes them, and nothing
	// else reads them.
	SetOptions(ctx context.Context, settings map[string]any) error
	// RewindFiles puts the files the agent's turns edited since before the user message id back, or with dryRun only
	// says what that would change. Files that cannot be put back are the answer's Reason, not an error.
	RewindFiles(ctx context.Context, id string, dryRun bool) (FileChanges, error)
	// RewindConversation takes the conversation back. done gets the id of the conversation the agent goes on under, ""
	// when it keeps its own. After an error the agent goes on as before, or has ended. The host logs the rewind in done,
	// so a connection that calls it before Host.Ended may do so for an agent that has ended.
	RewindConversation(r Rewind, done func(conversation string, err error)) error
	// Usage is the agent's own report of the plan's usage and limits.
	Usage(ctx context.Context) (json.RawMessage, error)
}

// Host is what a Connection tells of its agent. The connection makes one call at a time, in the order of what the agent
// did, also for what an operation causes.
type Host interface {
	// Event is an event for the chat: what the agent writes, asks for and runs, its mode, and its turns' ends.
	Event(e chat.Event)
	// Taken says that the agent took the message id in.
	Taken(id string)
	// Joins is Taken for a message that joins the open turn, unless the owner stopped that turn since: it then does nothing
	// and reports false. The Interrupt of that stop may still be on its way, with the message among the queued ones.
	Joins(id string) bool
	// Dropped names queued messages that the agent no longer holds after an interrupt.
	Dropped(ids []string)
	// Ended says that an agent that had answered writes no more: only its exit follows.
	Ended()
}

// Message is a message for the agent. ID is a UUID.
type Message struct {
	ID, Text string
	Images   []Image
}

// Image is one picture of a message: its media type and its base64 data.
type Image struct{ Mime, Data string }

// Rewind names the user message a conversation goes back to before, and the latest one the host knows of. Reply is the
// uuid of the agent's last message before Message, "" for none, and Unanswered how many user messages between the two got
// no reply. Later are the user messages after Message, oldest first.
type Rewind struct {
	Message, Latest, Reply string
	Unanswered             int
	Later                  []string
}

// FileChanges is what a rewind of the files would change: the files, by absolute path, and the lines it would add and
// take out. Reason says why the agent cannot rewind them, "" when it can.
type FileChanges struct {
	Files      []string `json:"files"`
	Insertions int      `json:"insertions"`
	Deletions  int      `json:"deletions"`
	Reason     string   `json:"reason,omitempty"`
}

// Unsupported is an agent, or a version of it, that does not know an operation, in words for the owner.
type Unsupported struct{ Reason string }

func (u *Unsupported) Error() string { return u.Reason }

// NotReady is why an agent does not work until the owner does something, in words for the owner.
type NotReady struct{ Reason string }

func (n *NotReady) Error() string { return n.Reason }

// ErrEditDuringTurn refuses a rewind while a turn runs.
var ErrEditDuringTurn = errors.New("Edit when the turn ends")
