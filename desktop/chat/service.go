package chat

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nednella/orchestrator/desktop/internal/media"
	"github.com/nednella/orchestrator/desktop/internal/run"
	"github.com/nednella/orchestrator/desktop/threads"
	chatlog "github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/host"
	"github.com/nednella/orchestrator/internal/prompts"
)

// hostStarting is how long a message waits for the host of a thread that is still starting to listen.
const hostStarting = 3 * time.Second

// Service is bound to the front end.
type Service struct {
	c          *Chats
	files      *files
	projectDir func(project string) string
	ctx        func() context.Context
	// noRewind is why Edit from here is off for the threads of an agent, by its name, for this run of the app, once the
	// agent did not know a rewind request.
	noRewind sync.Map
}

// NewService binds the chats; runner runs git, projectDir gives a project's folder, "" for none, and ctx gives the
// app's context at call time.
func NewService(c *Chats, runner run.Runner, projectDir func(project string) string, ctx func() context.Context) *Service {
	return &Service{c: c, files: newFiles(runner), projectDir: projectDir, ctx: ctx}
}

// ChatHistory is the thread's logged events with a seq above after, live or settled. Call ChatWatch first and merge the
// two by seq: an event logged in between comes in both.
func (v *Service) ChatHistory(id string, after int64) ([]chatlog.Event, error) {
	ch, err := v.c.threads.ChatOf(id)
	if err != nil {
		return nil, err
	}
	events, err := chatlog.ReadLog(ch.Log, after)
	if err != nil {
		log.Printf("orchestrator: reading the chat log of %s: %v", id, err)
		return nil, fmt.Errorf("Could not read the chat of thread %s", id)
	}
	return shown(events), nil
}

// ChatWatch sends the thread's events from now on as chat:<id> events, deltas among them.
func (v *Service) ChatWatch(id string) error {
	ch, err := v.live(id)
	if err != nil {
		return err
	}
	return v.c.watch(ch)
}

// ChatUnwatch stops the thread's chat:<id> events.
func (v *Service) ChatUnwatch(id string) { v.c.unwatch(id) }

// Sent is a message ChatSend gave to Claude: the id it is logged under, and what the user should know when only its
// text went out.
type Sent struct {
	ID     string `json:"id"`
	Notice string `json:"notice,omitempty"`
}

// ChatSend gives the message, its images saved in the thread's media folder, to Claude: as the user's at once when the
// thread is idle, as queued while a turn runs, and as the reason to deny each approval that waits. A settled thread is
// woken for it. Each of sideChats, side chats of the thread, goes with the message as one block of its questions and
// answers, which Claude reads after the message's words; the chat shows the words alone. A side chat's first message
// names it.
func (v *Service) ChatSend(id, text string, images []media.Image, sideChats []string) (Sent, error) {
	return v.send(id, text, images, sideChats, hostStarting)
}

// send is ChatSend with wait as the longest the message waits for the thread's host to listen.
func (v *Service) send(id, text string, images []media.Image, sideChats []string, wait time.Duration) (Sent, error) {
	attached, err := v.sideChatsText(id, sideChats)
	if err != nil {
		return Sent{}, err
	}
	// A thread whose agent has not started holds every message, with its images saved, in order after its first one.
	if v.c.threads.Starts(id) {
		ch, err := v.c.threads.ChatOf(id)
		if err != nil {
			return Sent{}, err
		}
		files, err := media.SaveImages(ch.Media, images)
		if err != nil {
			return Sent{}, err
		}
		if v.c.threads.QueueDuringStart(id, messageOf(text, files, attached)) {
			return Sent{}, nil
		}
	}
	ch, err := v.awake(id)
	if err != nil {
		return Sent{}, err
	}
	files, err := media.SaveImages(ch.Media, images)
	if err != nil {
		return Sent{}, err
	}
	ctx := v.ctx()
	ready, cancel := context.WithTimeout(ctx, wait)
	err = host.Ready(ready, ch.Socket)
	cancel()
	m := messageOf(text, files, attached)
	var msg string
	if err == nil {
		msg, err = host.SendMessage(ctx, ch.Socket, m)
	}
	if errors.Is(err, host.ErrTooOldForImages) {
		return Sent{Notice: "Your text was sent, but this thread's host is too old for images. Restart the thread to send images."}, nil
	}
	if err != nil {
		return Sent{}, v.failed(id, "the message", err)
	}
	if err := v.c.threads.NameSideChat(id, text); err != nil {
		log.Printf("orchestrator: naming side chat %s: %v", id, err)
	}
	return Sent{ID: msg}, nil
}

// messageOf is the message for the host: the text with the side chats' block after it, which the chat shows without.
func messageOf(text string, files []string, attached string) host.Message {
	m := host.Message{Text: text, Files: files}
	if attached != "" {
		m.Text, m.Body = strings.Join(slices.DeleteFunc([]string{text, attached}, func(s string) bool { return s == "" }), "\n\n"), text
	}
	return m
}

// SideChatStart starts a side chat of the thread parent, a fork of its conversation at its latest finished reply, and
// sends it text and images as its first message when there are any, with the parent's model. A first message that does
// not go deletes the side chat, so a failed start leaves nothing behind.
func (v *Service) SideChatStart(parent, text string, images []media.Image) (threads.Thread, error) {
	side, err := v.c.threads.StartSideChat(parent)
	if err != nil || strings.TrimSpace(text) == "" && len(images) == 0 {
		return side, err
	}
	if _, err := v.send(side.ID, text, images, nil, sideChatReady); err != nil {
		if err := v.c.threads.DeleteSideChat(side.ID, false); err != nil {
			log.Printf("orchestrator: removing side chat %s, which did not take its first message: %v", side.ID, err)
		}
		return threads.Thread{}, err
	}
	return side, nil
}

// sideChatReady is how long a new side chat's first message waits for its host to listen.
const sideChatReady = 10 * time.Second

// sideChatsText is the block of the side chats ids of the thread id that a message carries, "" for none. An id that is
// not a side chat of the thread refuses the message.
func (v *Service) sideChatsText(id string, ids []string) (string, error) {
	mine := v.c.threads.SideChatsOf(id)
	var blocks []string
	for _, side := range ids {
		if !slices.Contains(mine, side) {
			return "", fmt.Errorf("%s is not a side chat of this thread", side)
		}
		ch, err := v.c.threads.ChatOf(side)
		if err != nil {
			return "", err
		}
		events, err := chatlog.ReadLog(ch.Log, 0)
		if err != nil {
			log.Printf("orchestrator: reading the chat log of %s: %v", side, err)
			return "", errors.New("Could not read the side chat")
		}
		blocks = append(blocks, prompts.SideChat(v.c.threads.Title(side), sideChatTurns(events)))
	}
	return strings.Join(blocks, "\n\n"), nil
}

// sideChatTurns are the questions asked in a side chat and its answers: what came after its host first started, since
// the chat it was forked with is its parent's. An answer is the side chat's own replies to the question, joined.
func sideChatTurns(events []chatlog.Event) []prompts.SideChatTurn {
	started := chatlog.OwnStart(events)
	if started < 0 {
		return nil
	}
	var turns []prompts.SideChatTurn
	var answer []string
	end := func() {
		if len(turns) > 0 {
			turns[len(turns)-1].Answer = strings.Join(answer, "\n\n")
		}
		answer = nil
	}
	for _, e := range events[started:] {
		switch {
		case e.Kind == chatlog.KindUser && e.Parent == "":
			end()
			turns = append(turns, prompts.SideChatTurn{Question: cmp.Or(e.Body, strings.TrimPrefix(e.Text, threads.AppPrompt))})
		case e.Kind == chatlog.KindMessage && e.Agent == "" && len(turns) > 0 && strings.TrimSpace(e.Text) != "":
			answer = append(answer, e.Text)
		}
	}
	end()
	return turns
}

// ChatInterrupt stops the thread's turn.
func (v *Service) ChatInterrupt(id string) error {
	ch, err := v.live(id)
	if err != nil {
		return err
	}
	return v.failed(id, "the interrupt", host.Interrupt(v.ctx(), ch.Socket))
}

// ChatSendNow interrupts the turn so Claude takes in the queued message now.
func (v *Service) ChatSendNow(id, message string) error {
	ch, err := v.live(id)
	if err != nil {
		return err
	}
	return v.failed(id, "Send now", host.SendNow(v.ctx(), ch.Socket, message))
}

// ChatAnswer allows or denies the approval request; a deny tells Claude message.
func (v *Service) ChatAnswer(id, request string, allow bool, message string) error {
	ch, err := v.live(id)
	if err != nil {
		return err
	}
	return v.failed(id, "the answer", host.Answer(v.ctx(), ch.Socket, request, allow, message))
}

// ChatAnswerInput allows the approval request with input, a JSON object, in place of the tool's own: a question's
// answers.
func (v *Service) ChatAnswerInput(id, request, input string) error {
	ch, err := v.live(id)
	if err != nil {
		return err
	}
	if !json.Valid([]byte(input)) {
		return errors.New("The answer is not valid JSON")
	}
	return v.failed(id, "the answer", host.AnswerWith(v.ctx(), ch.Socket, request, json.RawMessage(input)))
}

// ChatFiles is the files of the thread's folder that best match query, for an @ mention: those git tracks and those
// it does not ignore. A folder outside git has none.
func (v *Service) ChatFiles(id, query string) ([]string, error) {
	ch, err := v.c.threads.ChatOf(id)
	if err != nil {
		return nil, err
	}
	return v.filesIn(ch.Dir, query, "thread "+id)
}

// ProjectFiles is the files of the project's folder, where a new thread starts, that best match query, as ChatFiles.
func (v *Service) ProjectFiles(project, query string) ([]string, error) {
	dir := v.projectDir(project)
	if dir == "" {
		return nil, fmt.Errorf("No project %s", project)
	}
	return v.filesIn(dir, query, "project "+project)
}

// filesIn is the files of dir that best match query; of names whose files they are, for the error.
func (v *Service) filesIn(dir, query, of string) ([]string, error) {
	if dir == "" {
		return []string{}, nil
	}
	paths, err := v.files.list(v.ctx(), dir)
	if err != nil {
		log.Printf("orchestrator: listing the files of %s in %s: %v", of, dir, err)
		return nil, fmt.Errorf("Could not list the files of %s", of)
	}
	return rankFiles(paths, query, fileLimit), nil
}

// ProjectCommands is the slash commands the project's threads on the agent provider reported last, none before any of them
// has run.
func (v *Service) ProjectCommands(project, provider string) ([]Command, error) {
	if v.projectDir(project) == "" {
		return nil, fmt.Errorf("No project %s", project)
	}
	commands, err := v.c.commands.list(project, provider)
	if err != nil {
		log.Printf("orchestrator: %v", err)
		return []Command{}, nil
	}
	return commands, nil
}

// FilesRewind is what Edit from here offers for a thread's files. Offered is false for a thread in the project folder,
// whose files a rewind never touches. Reason says why they cannot be rewound, "" when they can; Files, Insertions and
// Deletions are what a rewind of them would change.
type FilesRewind struct {
	Offered    bool     `json:"offered"`
	Reason     string   `json:"reason"`
	Files      []string `json:"files"`
	Insertions int      `json:"insertions"`
	Deletions  int      `json:"deletions"`
}

// RewindFilesOffer is whether Edit from here offers to put the thread's files back, and why it cannot when it does
// not, with no dry run: the thread is not woken for it.
func (v *Service) RewindFilesOffer(id string) FilesRewind {
	_, inProject, reason := v.c.threads.FilesRewind(id)
	return FilesRewind{Offered: !inProject, Reason: sentence(reason), Files: []string{}}
}

// RewindPreview is what a rewind of the thread's files to before its user message would change, from Claude's dry run,
// with nothing changed. A settled thread is woken for it, as a message would wake it.
func (v *Service) RewindPreview(id, message string) (FilesRewind, error) {
	if off := v.RewindOff(id); off != "" {
		return FilesRewind{}, errors.New(off)
	}
	preview := v.RewindFilesOffer(id)
	if !preview.Offered || preview.Reason != "" {
		return preview, nil
	}
	ch, err := v.awake(id)
	if err != nil {
		return FilesRewind{}, err
	}
	dir, _, reason := v.c.threads.FilesRewind(id)
	if reason != "" {
		preview.Reason = sentence(reason)
		return preview, nil
	}
	changes, err := host.PreviewRewind(v.ctx(), ch.Socket, message, dir)
	if err != nil {
		return FilesRewind{}, v.rewindFailed(ch, "the rewind's dry run", err)
	}
	preview.Reason, preview.Insertions, preview.Deletions = changes.Reason, changes.Insertions, changes.Deletions
	if changes.Files != nil {
		preview.Files = changes.Files
	}
	return preview, nil
}

// RewindTo takes the thread's conversation back to before its user message and returns that message's text, for the
// composer. With files it first puts back the files Claude's turns edited since, which it does only in the worktree
// orchestrator made for the thread while nobody else works there. A settled thread is woken first, as a message would wake
// it. When anything fails, the chat log and the files are left as they were, unless the files were put back and the
// conversation then was not, which the error says.
func (v *Service) RewindTo(id, message string, files bool) (string, error) {
	if off := v.RewindOff(id); off != "" {
		return "", errors.New(off)
	}
	if _, inProject, _ := v.c.threads.FilesRewind(id); files && inProject {
		return "", errors.New("The files of the project folder are never rewound")
	}
	ch, err := v.awake(id)
	if err != nil {
		return "", err
	}
	within := ""
	if files {
		dir, _, reason := v.c.threads.FilesRewind(id)
		if reason != "" {
			return "", errors.New(sentence(reason))
		}
		within = dir
	}
	if err := v.c.threads.SessionOpens(id); err != nil {
		return "", err
	}
	prefill, err := host.Rewind(v.ctx(), ch.Socket, message, within)
	return prefill, v.rewindFailed(ch, "the rewind", err)
}

// RewindOff is why Edit from here is off for the thread: its agent cannot rewind, or did not know a rewind request in
// this run of the app; "" while it works.
func (v *Service) RewindOff(id string) string {
	ch, err := v.c.threads.ChatOf(id)
	if err != nil {
		return ""
	}
	if !ch.Agent.Capabilities.RewindConversation {
		return ch.Agent.Label + " cannot rewind a conversation"
	}
	off, _ := v.noRewind.Load(ch.Agent.Provider)
	reason, _ := off.(string)
	return reason
}

// rewindFailed is failed for a rewind op. When the agent does not know a rewind request, Edit from here is off for its
// threads for the rest of the app's run; a host from before the rewind ops cannot rewind until the thread starts again.
func (v *Service) rewindFailed(ch threads.Chat, what string, err error) error {
	id := ch.ID
	refused := (*host.Refused)(nil)
	switch {
	case !errors.As(err, &refused):
	case refused.Unsupported:
		off := sentence(refused.Reason)
		v.noRewind.LoadOrStore(ch.Agent.Provider, off)
		log.Printf("orchestrator: thread %s did not take %s: %v", id, what, err)
		return errors.New(off)
	case strings.HasPrefix(refused.Reason, "unknown op"):
		log.Printf("orchestrator: thread %s did not take %s: %v", id, what, err)
		return fmt.Errorf("Thread %s runs under a host from before Edit from here; put it to sleep and wake it to edit", id)
	}
	return v.failed(id, what, err)
}

// ChatPending is the approval each live thread waits on.
func (v *Service) ChatPending() []Pending { return v.c.pending() }

// live is the chat of a thread that runs.
func (v *Service) live(id string) (threads.Chat, error) {
	ch, err := v.c.threads.ChatOf(id)
	if err != nil {
		return threads.Chat{}, err
	}
	if ch.Starting {
		return threads.Chat{}, fmt.Errorf("Thread %s is still starting", id)
	}
	if !ch.Live {
		return threads.Chat{}, fmt.Errorf("Thread %s is asleep", id)
	}
	return ch, nil
}

// awake is the chat of a thread that runs, woken first when it has settled, once a change of its agent has ended. When another wake started it first, it is
// that wake's chat, once its host listens.
func (v *Service) awake(id string) (threads.Chat, error) {
	v.c.threads.AwaitChange(v.ctx(), id)
	ch, err := v.c.threads.ChatOf(id)
	if err == nil && ch.Starting {
		return threads.Chat{}, fmt.Errorf("Thread %s is still starting", id)
	}
	if err != nil || ch.Live {
		return ch, err
	}
	woken, err := v.c.threads.Wake(id)
	if err == nil {
		return woken, nil
	}
	ch, again := v.c.threads.ChatOf(id)
	if again != nil || !ch.Live {
		return threads.Chat{}, err
	}
	ready, cancel := context.WithTimeout(v.ctx(), hostStarting)
	defer cancel()
	return ch, v.failed(id, "the wake", host.Ready(ready, ch.Socket))
}

// failed is the host's own reason when it refused, else why the thread did not take what, in plain words, with the
// error that reaching the host gave in the log only.
func (v *Service) failed(id, what string, err error) error {
	if err == nil {
		return nil
	}
	log.Printf("orchestrator: thread %s did not take %s: %v", id, what, err)
	if refused := (*host.Refused)(nil); errors.As(err, &refused) {
		return errors.New(sentence(refused.Reason))
	}
	return fmt.Errorf("Thread %s did not take %s", id, what)
}

func sentence(s string) string {
	if s == "" {
		return s
	}
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}
