// Package prompts holds the texts orchestrator gives to agents and prints for them, as Markdown files.
// Each file starts with an HTML comment that names its {token} placeholders; the callers fill them in.
package prompts

import (
	"cmp"
	_ "embed"
	"strconv"
	"strings"
)

var (
	//go:embed digest.md
	digest string
	//go:embed browser.md
	browser string
	//go:embed setup-brief.md
	setupBrief string
	//go:embed setup-start.md
	setupStart string
	//go:embed pr-update.md
	prUpdate string
	//go:embed pr-comment.md
	prComment string
	//go:embed pr-comments.md
	prComments string
	//go:embed pr-checks.md
	prChecks string
	//go:embed pr-conflict.md
	prConflict string
	//go:embed start-issue-branch.md
	startIssueBranch string
	//go:embed base.md
	base string
	//go:embed github.md
	github string
	//go:embed read.md
	read string
	//go:embed write.md
	write string
	//go:embed access-change.md
	accessChange string
	//go:embed earlier-chat.md
	earlierChat string
	//go:embed earlier-chat-cut.md
	earlierChatCut string
	//go:embed issue.md
	issue string
	//go:embed fork.md
	fork string
	//go:embed child.md
	child string
	//go:embed orchestrator.md
	orchestrator string
	//go:embed plan-only.md
	planOnly string
	//go:embed stopped-over.md
	stoppedOver string
	//go:embed read-refused.md
	readRefused string
	//go:embed codex-questions.md
	codexQuestions string
	//go:embed codex-sandbox.md
	codexSandbox string
	//go:embed delegated.md
	delegated string
	//go:embed from-thread.md
	fromThread string
	//go:embed child-done.md
	childDone string
	//go:embed child-later.md
	childLater string
	//go:embed child-media.md
	childMedia string
	//go:embed child-no-reply.md
	childNoReply string
	//go:embed handover.md
	handover string
	//go:embed side-chat.md
	sideChat string
	//go:embed side-chat-turn.md
	sideChatTurn string
	//go:embed side-chat-no-answer.md
	sideChatNoAnswer string
	//go:embed project-rules.md
	projectRules string
	//go:embed project-rules-cut.md
	projectRulesCut string
	//go:embed denied.md
	denied string
	//go:embed denied-no-reason.md
	deniedNoReason string
	//go:embed denied-images.md
	deniedImages string
	//go:embed tool-delegate.md
	toolDelegate string
	//go:embed tool-threads.md
	toolThreads string
	//go:embed tool-read.md
	toolRead string
	//go:embed tool-send.md
	toolSend string
	//go:embed tool-wait.md
	toolWait string
	//go:embed tool-stop.md
	toolStop string
	//go:embed tool-note.md
	toolNote string
	//go:embed tool-issue.md
	toolIssue string
	//go:embed tool-new_thread.md
	toolNewThread string
	//go:embed tool-show.md
	toolShow string
	//go:embed tool-track.md
	toolTrack string
	//go:embed tool-branch.md
	toolBranch string
	//go:embed temp-branch.md
	tempBranch string
	//go:embed tool-refresh.md
	toolRefresh string
	//go:embed tool-browser.md
	toolBrowser string
)

// ProjectRules follow the prompt of a thread whose agent does not read the file the project keeps its rules in.
func ProjectRules(file, rules string) string {
	return strings.NewReplacer("{file}", file, "{rules}", rules).Replace(body(projectRules))
}

// CutProjectRules are ProjectRules for a file too long to give whole, whose text ends at 64 KB.
func CutProjectRules(file, rules string) string {
	return ProjectRules(file, rules) + "\n\n" + strings.ReplaceAll(body(projectRulesCut), "{file}", file)
}

// Digest is what the weekly digest run asks Claude to do, given the names the project depends on.
func Digest(dependencies []string) string {
	return strings.Replace(body(digest), "{dependencies}", strings.Join(dependencies, "\n"), 1)
}

// Browser is appended to a thread's system prompt when it has a browser.
func Browser() string { return body(browser) }

// Base starts the system prompt of every thread: where it runs, when to use the orchestrator tools, and the rules every
// thread keeps. askTool is the tool its agent asks the owner a question with.
func Base(askTool string) string { return strings.ReplaceAll(body(base), "{ask}", askTool) }

// GitHub is how gh and git reach GitHub in a thread, and what orchestrator refuses them.
func GitHub() string { return body(github) }

// TempBranch follows Base in the system prompt of a thread on a temporary branch: it names the branch before its first commit.
func TempBranch() string { return body(tempBranch) }

// Read follows Base in the system prompt of a thread that starts in plan mode: what it may do and how it hands work on.
func Read() string { return body(read) }

// Write is what a thread learns when the owner switches it from Read to Write: plan mode is off.
func Write() string { return body(write) }

// AccessChange is the owner's message text with note before it, for the first message after the owner changed the
// thread's access: the thread's system prompt cannot change, so the note says what is different now.
func AccessChange(note, text string) string {
	return strings.NewReplacer("{note}", note, "{text}", text).Replace(body(accessChange))
}

// EarlierChat is the first message, text, that the new agent of a thread gets after the owner changed its agent, with
// history, the thread's chat until then, before it. token, a new random one each time, is in the lines around the history,
// so none of its own lines can pass for their end. left is how many of the oldest entries the history leaves out.
func EarlierChat(token, history string, left int, text string) string {
	if left > 0 {
		history = strings.Replace(body(earlierChatCut), "{count}", strconv.Itoa(left), 1) + "\n\n" + history
	}
	return strings.NewReplacer("{token}", token, "{history}", history, "{text}", text).Replace(body(earlierChat))
}

// Issue follows Base in the system prompt of a thread that works on the GitHub issue number.
func Issue(number int) string {
	return strings.Replace(body(issue), "{number}", strconv.Itoa(number), 1)
}

// Fork follows Base in the system prompt of a fork of the thread called title: it has no branch of its own.
func Fork(title string) string { return strings.Replace(body(fork), "{title}", quotable(title), 1) }

// Child follows Base in the system prompt of a thread that the thread called parent
// started with delegate: its first message is its task, and its last reply of each turn is its result.
func Child(parent string) string {
	return strings.NewReplacer("{parent}", quotable(parent), "{most}", strconv.Itoa(ResultMost)).Replace(body(child))
}

// ResultMost is how many characters of a child's last reply its result gives. Child tells the child to keep its reply
// under it.
const ResultMost = 16000

// Orchestrator follows Base in the system prompt of an orchestrator, in place of Read: it plans, delegates and
// reviews, and its children get up to grant access. askTool is as for Base.
func Orchestrator(grant, askTool string) string {
	return strings.NewReplacer("{grant}", grant, "{ask}", askTool).Replace(body(orchestrator))
}

// PlanOnly is the reason a plan-only thread's ask to leave plan mode is refused with. askTool is as for Base.
func PlanOnly(askTool string) string { return strings.ReplaceAll(body(planOnly), "{ask}", askTool) }

// ReadRefused is why a Read thread's edit is refused, for an agent whose own plan mode does not refuse it.
func ReadRefused() string { return body(readRefused) }

// CodexQuestions is the tool a thread of Codex asks its questions with. Codex's own prompt names another one, which
// waits for no answer.
func CodexQuestions() string { return body(codexQuestions) }

// CodexSandbox is what a thread of Codex must know of the sandbox its commands run in: which of them fail there, and
// how to run those. Without it Codex reports the failure and does not ask to leave the sandbox.
func CodexSandbox() string { return body(codexSandbox) }

// StoppedOver asks the agent to take up the message that it had just been given when a stop ended its turn.
func StoppedOver() string { return body(stoppedOver) }

// Delegated is the first message of a child thread: the task that the thread called parent gave it.
func Delegated(parent, task string) string {
	return strings.NewReplacer("{parent}", quotable(parent), "{task}", task).Replace(body(delegated))
}

// FromThread is a message that the thread called title, of that id, sends to another thread with the send tool.
func FromThread(title, id, text string) string {
	return strings.NewReplacer("{title}", quotable(title), "{id}", id, "{text}", text).Replace(body(fromThread))
}

// ChildDone tells a thread the result of a turn of its child, the thread of that id that does the task called title:
// how the turn ended, as outcome says ("completed", "failed: <why>" or "was stopped by the owner"), the child's last
// reply, and the notes that MediaNotes gives for it. later marks a turn after the one whose result came first, so the
// result is not taken for a copy.
func ChildDone(title, id, outcome, reply, notes string, later bool) string {
	text := childDone
	if later {
		text = childLater
	}
	if reply == "" {
		reply = body(childNoReply)
	}
	return strings.NewReplacer("{title}", quotable(title), "{id}", id, "{outcome}", outcome, "{result}", reply+notes).Replace(body(text))
}

// Shown is one item a thread showed the owner, as its result names it: its kind, image or text, its caption, and an
// image's file.
type Shown struct{ Kind, Caption, File string }

// MediaNotes follow the last reply of the thread id where a result or a wait gives it: what the thread showed the
// owner in its turn. They are "" when it showed nothing.
func MediaNotes(id string, shown []Shown) string {
	if len(shown) == 0 {
		return ""
	}
	items := make([]string, len(shown))
	for i, s := range shown {
		items[i] = "- " + s.Kind
		if caption := strings.Join(strings.Fields(s.Caption), " "); caption != "" {
			items[i] += ": " + caption
		}
		if s.File != "" {
			items[i] += " (" + s.File + ")"
		}
	}
	return "\n\n" + strings.NewReplacer("{id}", id, "{items}", strings.Join(items, "\n")).Replace(body(childMedia))
}

// quotable is a thread's title as a text may quote it. A title is the owner's to edit, and a thread may set its child's,
// so it is kept to one line and its double quotes become single ones: it cannot add a line of its own to the prompt or
// end the quotes it stands in.
func quotable(title string) string {
	return strings.ReplaceAll(strings.Join(strings.Fields(title), " "), `"`, "'")
}

// SideChatTurn is one question of a side chat and the answer to it, "" while it has none.
type SideChatTurn struct{ Question, Answer string }

// SideChat is the block a message carries when the owner attaches the side chat called title to it: its questions and
// answers in order.
func SideChat(title string, turns []SideChatTurn) string {
	exchange := make([]string, len(turns))
	for i, t := range turns {
		answer := cmp.Or(t.Answer, body(sideChatNoAnswer))
		exchange[i] = strings.NewReplacer("{question}", t.Question, "{answer}", answer).Replace(body(sideChatTurn))
	}
	return strings.NewReplacer("{title}", quotable(title), "{exchange}", strings.Join(exchange, "\n\n")).Replace(body(sideChat))
}

// Handover ends the system prompt of a thread that another thread asked for, with the context that thread gave.
func Handover(context string) string { return strings.Replace(body(handover), "{context}", context, 1) }

// Denied is the reason a tool call is denied with when the user sends a message while it waits for their approval:
// the text, then the paths of the images it carries, since a reason holds no image.
func Denied(text string, images []string) string {
	reason := strings.Replace(body(denied), "{text}", text, 1)
	if len(images) == 0 {
		return reason
	}
	if strings.TrimSpace(text) == "" {
		reason = body(deniedNoReason)
	}
	return reason + "\n\n" + strings.Replace(body(deniedImages), "{files}", strings.Join(images, "\n"), 1)
}

// DeniedWithoutReason is the reason a tool call is denied with when the user gives none.
func DeniedWithoutReason() string { return body(deniedNoReason) }

// Tool is the description of an orchestrator tool, by its name; empty for a name that is not one.
func Tool(name string) string {
	switch name {
	case "delegate":
		return body(toolDelegate)
	case "threads":
		return body(toolThreads)
	case "read":
		return body(toolRead)
	case "send":
		return body(toolSend)
	case "wait":
		return body(toolWait)
	case "stop":
		return body(toolStop)
	case "note":
		return body(toolNote)
	case "issue":
		return body(toolIssue)
	case "new_thread":
		return body(toolNewThread)
	case "show":
		return body(toolShow)
	case "track":
		return body(toolTrack)
	case "branch":
		return body(toolBranch)
	case "refresh":
		return body(toolRefresh)
	case "browser":
		return body(toolBrowser)
	}
	return ""
}

// SetupBrief is added to the system prompt of the thread that sets up a project's repository.
func SetupBrief() string { return body(setupBrief) }

// SetupStart is what the thread that sets up a project's repository starts with.
func SetupStart() string { return body(setupStart) }

// PRNews is what is new on a PR since its thread was last told: comments and reviews, the checks that fail on the
// commit Head (none when FailedChecks is empty) and a conflict with the base branch.
type PRNews struct {
	Comments     int
	Head         string
	FailedChecks []string
	Conflict     bool
}

// PRUpdate is what a thread is sent when its PR, number n at url, has news.
func PRUpdate(n int, url string, news PRNews) string {
	var events []string
	switch {
	case news.Comments == 1:
		events = append(events, body(prComment))
	case news.Comments > 1:
		events = append(events, strings.Replace(body(prComments), "{count}", strconv.Itoa(news.Comments), 1))
	}
	if len(news.FailedChecks) > 0 {
		events = append(events, strings.NewReplacer("{head}", news.Head, "{names}", strings.Join(news.FailedChecks, ", ")).Replace(body(prChecks)))
	}
	if news.Conflict {
		events = append(events, body(prConflict))
	}
	return strings.NewReplacer("{n}", strconv.Itoa(n), "{url}", url, "{events}", strings.Join(events, "\n")).Replace(body(prUpdate))
}

// StartIssue is what a thread for an issue is started with when the project defines no action for it.
// {n} is the issue number, {title} its title and {branch} the branch orchestrator makes for it.
func StartIssue() string { return body(startIssueBranch) }

// body drops the leading comment and the final newline of a file.
func body(file string) string {
	if strings.HasPrefix(file, "<!--") {
		_, file, _ = strings.Cut(file, "-->\n\n")
	}
	return strings.TrimSuffix(file, "\n")
}
