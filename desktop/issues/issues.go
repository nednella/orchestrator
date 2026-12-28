// Package issues reads a project's GitHub issues into queue sections and starts threads for them.
package issues

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nednella/orchestrator/desktop/github"
	"github.com/nednella/orchestrator/desktop/internal/run"
	"github.com/nednella/orchestrator/desktop/internal/scoped"
	"github.com/nednella/orchestrator/desktop/internal/warn"
	"github.com/nednella/orchestrator/desktop/threads"
	"github.com/nednella/orchestrator/internal/agents"
	"github.com/nednella/orchestrator/internal/project"
	"github.com/nednella/orchestrator/internal/thread"
	"github.com/nednella/orchestrator/internal/util"
)

// Threads is what the issues need of the thread list.
type Threads interface {
	Current() project.Project
	ProjectByKey(key string) (project.Project, bool)
	IssueThreads() map[int]string
	List() []threads.Thread
	CreateIssue(proj project.Project, title, text string, issue int, action project.Action, labels []string, handover string, o threads.StartOptions) (view threads.Thread, did threads.IssueStart, err error)
}

// Issue is a GitHub issue placed in a section of the queue.
type Issue struct {
	Number    int           `json:"number"`
	Title     string        `json:"title"`
	Type      string        `json:"type"`
	Section   string        `json:"section"`
	Actions   []string      `json:"actions"` // names of what can start a thread for it, the default first
	Access    thread.Access `json:"access"`  // the access the default action starts its thread with
	Moves     []string      `json:"moves"`   // names of the sections it can be dropped into, in queue order
	URL       string        `json:"url"`
	ThreadID  string        `json:"threadId"`
	Author    string        `json:"author"`
	Assignees []string      `json:"assignees"`
	Labels    []string      `json:"labels"`
	Ignored   []string      `json:"ignored"` // why each model: and effort: label the agent rejects is skipped
	CreatedAt int64         `json:"createdAt"`
	UpdatedAt int64         `json:"updatedAt"`
}

// Issues reads a project's open issues through the gh CLI and caches them per folder.
type Issues struct {
	run     run.Runner
	threads Threads
	agents  agents.Registry
	emit    func(event string, payload any)

	warn *warn.Warnings

	emitMu     sync.Mutex // one issues event is made and sent at a time, so the last one sent is the newest
	mu         sync.Mutex
	repos      map[string]string
	repoFailed map[string]time.Time // when gh last failed to name a folder's repo for a reason that may pass
	lists      map[string][]Issue
	moved      map[moveKey]relabel // the last move of each issue, for UndoMove
}

type moveKey struct {
	dir    string
	number int
}

// relabel is the label change a move made.
type relabel struct {
	removed []string
	added   string
}

// ErrIssuesDisabled is what List fails with when the repo has issues turned off; the front end matches its text.
var ErrIssuesDisabled = errors.New("issues are disabled for this repo")

// repoRetry is how long a failed lookup of a folder's repo is not repeated.
const repoRetry = 30 * time.Second

// New reads issues through run.
func New(runner run.Runner, threads Threads, registry agents.Registry, emit func(string, any)) *Issues {
	return &Issues{run: runner, threads: threads, agents: registry, emit: emit, warn: warn.New(emit), repos: map[string]string{}, repoFailed: map[string]time.Time{}, lists: map[string][]Issue{}, moved: map[moveKey]relabel{}}
}

// Repo is "owner/name" of the folder's GitHub repository, or "" when it has none or gh cannot say.
// A folder with no GitHub repo is remembered; a failure that may pass is warned about and tried again later.
func (i *Issues) Repo(ctx context.Context, dir string) string {
	repo, _ := i.repo(ctx, dir, false)
	return repo
}

// FindRepo is Repo, or an error when it is not known because the app is not connected to GitHub.
func (i *Issues) FindRepo(ctx context.Context, dir string) (string, error) {
	return i.repo(ctx, dir, false)
}

// FreshRepo is Repo asked of gh again, for a folder whose repo may have just changed.
func (i *Issues) FreshRepo(ctx context.Context, dir string) string {
	repo, _ := i.repo(ctx, dir, true)
	return repo
}

// repo answers from what gh said before unless fresh asks again. A known repo stays known
// while gh is asked and when it fails, so no screen sees the folder lose its repo for a moment.
func (i *Issues) repo(ctx context.Context, dir string, fresh bool) (string, error) {
	i.mu.Lock()
	known, ok := i.repos[dir]
	failedAt, failed := i.repoFailed[dir]
	i.mu.Unlock()
	if !fresh && (ok || (failed && time.Since(failedAt) < repoRetry)) {
		return known, nil
	}
	ctx, cancel := context.WithTimeout(ctx, run.GHTimeout)
	defer cancel()
	out, err := i.run(ctx, dir, "gh", "repo", "view", "--json", "nameWithOwner")
	var repo string
	if err == nil {
		var v struct {
			NameWithOwner string `json:"nameWithOwner"`
		}
		if err = json.Unmarshal(out, &v); err != nil {
			err = fmt.Errorf("reading gh repo view: %w", err)
		}
		repo = v.NameWithOwner
	}
	if errors.Is(err, github.ErrNotConnected) {
		if known != "" {
			return known, nil
		}
		return "", err // the app says so itself, and reads again once it is connected
	}
	if err != nil && !hasNoRepo(err) {
		i.mu.Lock()
		i.repoFailed[dir] = time.Now()
		i.mu.Unlock()
		if ctx.Err() == nil {
			i.warn.Report("github", repoFailure(err))
		}
		return known, nil
	}
	i.mu.Lock()
	i.repos[dir] = repo
	delete(i.repoFailed, dir)
	i.mu.Unlock()
	i.warn.Clear("github")
	return repo, nil
}

// repoFailure is what the owner reads when gh could not name the repo. GitHub gives the same answer for a repository that
// is not there and for one the token may not see.
func repoFailure(err error) string {
	if _, what, ok := strings.Cut(err.Error(), "Could not resolve to a Repository"); ok {
		return "GitHub shows no repository " + strings.TrimSuffix(util.FirstLine(what), " (repository)") + " The token may not have access to it."
	}
	return util.FirstLine(err.Error())
}

// hasNoRepo says whether gh failed because the folder has no GitHub repository, which no retry changes.
func hasNoRepo(err error) bool {
	msg := err.Error()
	for _, s := range []string{"no git remotes", "none of the git remotes", "not a git repository"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

// Cached returns the folder's issues if they were read before; it never runs gh.
func (i *Issues) Cached(dir string) ([]Issue, bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	list, ok := i.lists[dir]
	return slices.Clone(list), ok
}

// List returns the project's open issues; without a repo that is none. Refreshing asks gh again for the repo and the issues.
func (i *Issues) List(ctx context.Context, proj project.Project, refresh bool) ([]Issue, error) {
	dir := proj.Dir
	if refresh {
		i.mu.Lock()
		delete(i.lists, dir)
		i.mu.Unlock()
	} else if cached, ok := i.Cached(dir); ok {
		return cached, nil
	}
	repo, err := i.repo(ctx, dir, refresh)
	if err != nil {
		return nil, err
	}
	if repo == "" {
		return []Issue{}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, run.GHTimeout)
	defer cancel()
	out, err := i.run(ctx, dir, "gh", "issue", "list", "--state", "open", "--limit", "200", "--json", "number,title,labels,url,author,assignees,createdAt,updatedAt")
	if err != nil {
		if strings.Contains(err.Error(), "has disabled issues") {
			return nil, ErrIssuesDisabled
		}
		return nil, fmt.Errorf("listing issues: %w", err)
	}
	list, err := i.parseIssues(out, proj)
	if err != nil {
		return nil, err
	}
	i.mu.Lock()
	i.lists[dir] = list
	i.mu.Unlock()
	return slices.Clone(list), nil
}

type ghLogin struct {
	Login string `json:"login"`
}

func (i *Issues) parseIssues(data []byte, proj project.Project) ([]Issue, error) {
	var raw []struct {
		Number    int       `json:"number"`
		Title     string    `json:"title"`
		URL       string    `json:"url"`
		Author    ghLogin   `json:"author"`
		Assignees []ghLogin `json:"assignees"`
		Labels    []struct {
			Name string `json:"name"`
		} `json:"labels"`
		CreatedAt time.Time `json:"createdAt"`
		UpdatedAt time.Time `json:"updatedAt"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("reading gh issue list: %w", err)
	}
	type placed struct {
		section int
		issue   Issue
	}
	list := make([]placed, 0, len(raw))
	for _, r := range raw {
		labels := make([]string, len(r.Labels))
		for k, l := range r.Labels {
			labels[k] = l.Name
		}
		assignees := make([]string, len(r.Assignees))
		for k, a := range r.Assignees {
			assignees[k] = a.Login
		}
		at, section := proj.Section(labels)
		action, _ := pickAction(section, "")
		_, ignored := project.Pick(action, labels, i.agents.ValidModel)
		if ignored == nil {
			ignored = []string{}
		}
		list = append(list, placed{at, Issue{
			Number: r.Number, Title: r.Title, URL: r.URL, Section: section.Name, Actions: actionNames(section), Access: action.ThreadAccess(), Moves: proj.Moves(labels), Type: typeOf(labels),
			Author: r.Author.Login, Assignees: assignees, Labels: labels, Ignored: ignored,
			CreatedAt: util.Millis(r.CreatedAt), UpdatedAt: util.Millis(r.UpdatedAt),
		}})
	}
	slices.SortStableFunc(list, func(a, b placed) int { return cmp.Compare(a.section, b.section) })
	out := make([]Issue, len(list))
	for i, p := range list {
		out[i] = p.issue
	}
	return out, nil
}

func actionNames(s project.Section) []string {
	var names []string
	for _, a := range s.ActionList() {
		names = append(names, a.Name)
	}
	return names
}

func typeOf(labels []string) string {
	for _, t := range []string{"bug", "feature", "refactor", "chore"} {
		if slices.Contains(labels, "type:"+t) {
			return t
		}
	}
	return ""
}

// CachedRepo is the repo of a folder if gh was asked before; it never runs gh.
func (i *Issues) CachedRepo(dir string) string {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.repos[dir]
}

// WithThreads fills in which live thread each issue has.
func (i *Issues) WithThreads(list []Issue) []Issue {
	live := i.threads.IssueThreads()
	for k := range list {
		list[k].ThreadID = live[list[k].Number]
	}
	return list
}

// Emit sends the cached issues of the current project, when there are any, with their current threads. emitFor does
// it for any project; the window drops a list of a project it does not show.
func (i *Issues) Emit() { i.emitFor(i.threads.Current()) }

func (i *Issues) emitFor(proj project.Project) {
	// Each change of the threads sends one on a goroutine of its own, which reads the threads when it runs: without the
	// lock an older one could be sent after a newer one, and the window would keep the thread of an issue that ended.
	i.emitMu.Lock()
	defer i.emitMu.Unlock()
	if list, ok := i.Cached(proj.Dir); ok {
		i.emit("issues", scoped.Of(proj.Key(), i.WithThreads(list)))
	}
}

// Reload reads the project's issues afresh and sends them.
func (i *Issues) Reload(ctx context.Context, proj project.Project) {
	if _, err := i.List(ctx, proj, true); err == nil {
		i.Emit()
	}
}

// Start opens a thread for the issue with the action of its section that has the name given, or the
// section's default action when action is "". An issue that already has a live thread gets that thread back
// instead of a second agent, and one whose thread settled gets it woken, as did says. An issue not in the cached list
// may be new: the list is read again once. A new thread runs where an issue thread does, in its own worktree.
func (i *Issues) Start(ctx context.Context, proj project.Project, number int, action, handover string, o threads.StartOptions) (view threads.Thread, did threads.IssueStart, err error) {
	o.Place = ""
	for _, refresh := range []bool{false, true} {
		list, err := i.List(ctx, proj, refresh)
		if err != nil {
			return threads.Thread{}, threads.Kept, err
		}
		at := slices.IndexFunc(list, func(is Issue) bool { return is.Number == number })
		if at < 0 {
			continue
		}
		if refresh {
			i.emitFor(proj)
		}
		is := list[at]
		_, section := proj.Section(is.Labels)
		act, ok := pickAction(section, action)
		if !ok {
			return threads.Thread{}, threads.Kept, fmt.Errorf("issue #%d has no action %q", number, action)
		}
		return i.threads.CreateIssue(proj, fmt.Sprintf("#%d %s", number, is.Title), act.Render(number, is.Title, project.IssueBranch(number)), number, act, is.Labels, handover, o)
	}
	return threads.Thread{}, threads.Kept, fmt.Errorf("issue #%d is not open in this project", number)
}

// Move relabels the issue on GitHub so that it falls in the section, then reads the queue again.
func (i *Issues) Move(ctx context.Context, number int, section string) error {
	proj := i.threads.Current()
	list, err := i.List(ctx, proj, false)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(list, func(is Issue) bool { return is.Number == number })
	if at < 0 {
		return fmt.Errorf("issue #%d is not open in this project", number)
	}
	remove, add, ok := proj.Relabel(list[at].Labels, section)
	if !ok {
		return fmt.Errorf("issue #%d can not move to %q", number, section)
	}
	if err := i.editLabels(ctx, proj.Dir, number, []string{add}, remove); err != nil {
		return fmt.Errorf("moving issue #%d: %w", number, err)
	}
	i.mu.Lock()
	i.moved[moveKey{proj.Dir, number}] = relabel{removed: remove, added: add}
	i.mu.Unlock()
	i.Reload(ctx, proj)
	return nil
}

// UndoMove reverses the last move of the issue, whatever the moves of its section now allow.
func (i *Issues) UndoMove(ctx context.Context, number int) error {
	proj := i.threads.Current()
	key := moveKey{proj.Dir, number}
	i.mu.Lock()
	last, ok := i.moved[key]
	i.mu.Unlock()
	if !ok {
		return fmt.Errorf("issue #%d has no move to undo", number)
	}
	if err := i.editLabels(ctx, proj.Dir, number, last.removed, []string{last.added}); err != nil {
		return fmt.Errorf("undoing move of issue #%d: %w", number, err)
	}
	i.mu.Lock()
	delete(i.moved, key)
	i.mu.Unlock()
	i.Reload(ctx, proj)
	return nil
}

// editLabels adds and removes labels of the issue on GitHub; an empty label is skipped.
func (i *Issues) editLabels(ctx context.Context, dir string, number int, add, remove []string) error {
	args := []string{"issue", "edit", strconv.Itoa(number)}
	if add = slices.DeleteFunc(slices.Clone(add), func(l string) bool { return l == "" }); len(add) > 0 {
		args = append(args, "--add-label", strings.Join(add, ","))
	}
	if remove = slices.DeleteFunc(slices.Clone(remove), func(l string) bool { return l == "" }); len(remove) > 0 {
		args = append(args, "--remove-label", strings.Join(remove, ","))
	}
	ctx, cancel := context.WithTimeout(ctx, run.GHTimeout)
	defer cancel()
	_, err := i.run(ctx, dir, "gh", args...)
	return err
}

// pickAction is the action of the section with the name given, or its default for "".
func pickAction(s project.Section, name string) (project.Action, bool) {
	actions := s.ActionList()
	if name == "" {
		return actions[0], true
	}
	i := slices.IndexFunc(actions, func(a project.Action) bool { return a.Name == name })
	if i < 0 {
		return project.Action{}, false
	}
	return actions[i], true
}
