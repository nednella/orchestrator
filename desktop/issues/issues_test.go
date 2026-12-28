package issues_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nednella/orchestrator/desktop/internal/apptest"
	"github.com/nednella/orchestrator/desktop/internal/warn"
	"github.com/nednella/orchestrator/desktop/issues"
	"github.com/nednella/orchestrator/internal/agents"
	"github.com/nednella/orchestrator/internal/project"
	"github.com/nednella/orchestrator/internal/thread"
)

// noThreads is a thread list with nothing in it, for tests that only read issues.
type noThreads struct{ issues.Threads }

func TestAnIssueSaysTheAccessItsActionStartsWith(t *testing.T) {
	t.Parallel()
	h := apptest.NewWith(t, apptest.Options{Queue: `    queue_sections:
      - name: Ready
        labels: [ready]
        actions:
          - {name: Ask, command: "/ask {n}", access: read}
          - {name: Work, command: "/work {n}", access: full}
      - name: Inbox
        actions:
          - {name: Work, command: "/work {n}"}
`})
	got, err := h.Issues(false)
	if err != nil {
		t.Fatal(err)
	}
	for _, is := range got {
		want := thread.Supervised
		if is.Section == "Ready" {
			want = thread.Read
		}
		if is.Access != want {
			t.Errorf("issue %d in %q has access %q, want %q", is.Number, is.Section, is.Access, want)
		}
	}
}

func TestIssues(t *testing.T) {
	t.Parallel()
	h := newHarness(t)

	got, err := h.Issues(false)
	if err != nil {
		t.Fatal(err)
	}
	var placed []string
	for _, is := range got {
		placed = append(placed, fmt.Sprintf("%d:%s:%s:%s", is.Number, is.Section, strings.Join(is.Actions, "+"), is.Type))
	}
	want := []string{"7:Ready:Work+Plan:bug", "8:Plan:Investigate:feature", "11:Inbox:Investigate:", "9::Start:", "10::Start:chore", "12::Start:"}
	if !slices.Equal(placed, want) {
		t.Errorf("issues = %v, want %v", placed, want)
	}
	first := got[0]
	if first.Author != "sam" || !slices.Equal(first.Assignees, []string{"sam", "amy"}) || !slices.Equal(first.Labels, []string{"ready", "type:bug"}) ||
		first.CreatedAt != time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC).UnixMilli() || first.UpdatedAt <= first.CreatedAt {
		t.Errorf("issue 7 = %+v", first)
	}
	if raw, _ := json.Marshal(got[1]); !strings.Contains(string(raw), `"assignees":[]`) || !strings.Contains(string(raw), `"labels":["needs-plan","type:feature"]`) || !strings.Contains(string(raw), `"author":""`) {
		t.Errorf("issue 8 json = %s", raw)
	}
	if repo := h.Snapshot().Project.Repo; repo != "acme/widgets" {
		t.Errorf("repo = %q", repo)
	}
	if _, err := h.Issues(false); err != nil || h.GH.IssueCalls() != 1 {
		t.Errorf("cached call: err=%v, gh issue list ran %d times", err, h.GH.IssueCalls())
	}
	if _, err := h.Issues(true); err != nil || h.GH.IssueCalls() != 2 {
		t.Errorf("refresh: err=%v, gh issue list ran %d times", err, h.GH.IssueCalls())
	}

	s, err := h.StartIssue(7)
	if err != nil {
		t.Fatal(err)
	}
	if s.Issue != 7 || s.Action != "Work" || s.Title != "#7 Fix the thing that breaks when the window is narrow" {
		t.Errorf("thread = %+v", s)
	}
	eventually(t, "/ship sent", func() bool { return sent(t, h, s.ID, "/ship 7") })
	again, err := h.StartIssue(7)
	if err != nil || again.ID != s.ID {
		t.Errorf("second start = %+v, %v", again, err)
	}
	got, _ = h.Issues(false)
	if got[0].ThreadID != s.ID || got[1].ThreadID != "" {
		t.Errorf("thread ids = %q %q", got[0].ThreadID, got[1].ThreadID)
	}
	if _, err := h.StartIssue(999); err == nil {
		t.Error("starting an unknown issue succeeded")
	}
	plan, err := h.StartIssue(8)
	if err != nil {
		t.Fatal(err)
	}
	issuesEvent := func(number int) string {
		list := h.Rec.LastIssues()
		for _, is := range list {
			if is.Number == number {
				return is.ThreadID
			}
		}
		return "?"
	}
	eventually(t, "issues event with the thread", func() bool { return issuesEvent(7) == s.ID })
	if got := h.Rec.ProjectOf("issues"); got != "main" {
		t.Errorf("issues event project = %q", got)
	}
	if err := h.SettleThread(s.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "issues event after the thread ends", func() bool { return issuesEvent(7) == "" })
	eventually(t, "/investigate sent", func() bool { return sent(t, h, plan.ID, "/investigate 8") })
}

func TestStartReadsTheListAgainForANewIssue(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	if _, err := h.Issues(false); err != nil {
		t.Fatal(err)
	}
	h.GH.SetIssues(`[{"number":13,"title":"Just made","url":"https://x/13","labels":[]}]`)
	s, err := h.StartIssue(13)
	if err != nil || s.Issue != 13 {
		t.Fatalf("start of an issue made after the list was read = %+v, %v", s, err)
	}
	if h.GH.IssueCalls() != 2 {
		t.Errorf("gh issue list ran %d times, want 2", h.GH.IssueCalls())
	}
	eventually(t, "the issues event with the new issue", func() bool {
		return slices.ContainsFunc(h.Rec.LastIssues(), func(is issues.Issue) bool { return is.Number == 13 })
	})
}

func TestStartsAtOnceMakeOneThread(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	ids := make([]string, 4)
	var wg sync.WaitGroup
	for k := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := h.StartIssue(7)
			if err != nil {
				t.Error(err)
			}
			ids[k] = s.ID
		}()
	}
	wg.Wait()
	if got := slices.Compact(slices.Clone(ids)); len(got) != 1 || got[0] == "" {
		t.Errorf("starts got threads %v, want one", ids)
	}
	if n := len(h.Threads().List()); n != 1 {
		t.Errorf("%d threads, want 1", n)
	}
}

func TestIssuesWithoutRepo(t *testing.T) {
	t.Parallel()
	gh := &apptest.FakeGH{Repo: errors.New("gh repo view: exit status 1: not a git repository")}
	is := issues.New(gh.Run, noThreads{}, agents.New(nil, nil), func(string, any) {})
	list, err := is.List(context.Background(), project.Project{Dir: "/x"}, false)
	if err != nil || list == nil || len(list) != 0 {
		t.Errorf("List = %v, %v", list, err)
	}
	if repo := is.Repo(context.Background(), "/x"); repo != "" {
		t.Errorf("repo = %q", repo)
	}
}

func TestIssuesDisabled(t *testing.T) {
	t.Parallel()
	gh := &apptest.FakeGH{IssuesErr: errors.New("gh issue list: exit status 1: the 'acme/widgets' repository has disabled issues")}
	is := issues.New(gh.Run, noThreads{}, agents.New(nil, nil), func(string, any) {})
	if _, err := is.List(context.Background(), project.Project{Dir: "/x"}, false); err != issues.ErrIssuesDisabled {
		t.Errorf("List error = %v, want ErrIssuesDisabled", err)
	}
}

func TestStartSendsTheChosenActionsCommand(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	inbox, err := h.StartIssue(11)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "/investigate sent", func() bool { return sent(t, h, inbox.ID, "/investigate 11") })
	plan, err := h.StartIssueWith(7, "Plan")
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "/plan sent", func() bool { return sent(t, h, plan.ID, "/plan 7") })
	if _, err := h.StartIssueWith(8, "Plan"); err == nil || !strings.Contains(err.Error(), `no action "Plan"`) {
		t.Errorf("an action of another section: %v", err)
	}
}

func TestReadActionGivesTheIssueItsOneThread(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	plan, err := h.StartIssueWith(7, "Plan")
	if err != nil {
		t.Fatal(err)
	}
	if plan.Access != thread.Read || plan.Issue != 7 || plan.Action != "Plan" || plan.Title != "#7 Fix the thing that breaks when the window is narrow" {
		t.Errorf("plan = %+v", plan)
	}
	eventually(t, "claude in plan mode", func() bool { return strings.Contains(strings.Join(h.Args(t, plan.ID), " "), "--permission-mode plan") })
	eventually(t, "issue 7 links to its thread", func() bool { got, _ := h.Issues(false); return got[0].ThreadID == plan.ID })
	work, err := h.StartIssue(7)
	if err != nil {
		t.Fatal(err)
	}
	if work.ID != plan.ID || work.Access != thread.Read {
		t.Errorf("work = %+v, want the issue's Read thread %s back", work, plan.ID)
	}
}

func TestThreadKeepsItsActionAcrossRestarts(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	work, err := h.StartIssue(11)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := h.StartIssueWith(7, "Plan")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.SettleThread(plan.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "plan ended", func() bool {
		s, ok := h.Thread(plan.ID)
		return ok && s.State == thread.Settled
	})
	again := h.Restart(t)
	for id, want := range map[string]string{work.ID: "Investigate", plan.ID: "Plan"} {
		if s, ok := again.Thread(id); !ok || s.Action != want {
			t.Errorf("after a restart, thread %s = %+v, want action %q", id, s, want)
		}
	}
}

func TestIssueOfNoSectionSendsTheStartLine(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	s, err := h.StartIssue(10)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "start line sent", func() bool {
		return sent(t, h, s.ID, "APPLICATION_PROMPT: Work on issue #10 on branch `issue-10`: Maybe")
	})
}

func TestRepoFailureIsWarnedAboutAndNotRemembered(t *testing.T) {
	t.Parallel()
	gh := &apptest.FakeGH{Repo: errors.New("gh repo view: exit status 1: error connecting to api.github.com\nsecond line")}
	var warnings []warn.Warning
	is := issues.New(gh.Run, noThreads{}, agents.New(nil, nil), func(event string, payload any) {
		if w, ok := payload.(warn.Warning); ok && event == "warnings" {
			warnings = append(warnings, w)
		}
	})
	ctx := context.Background()
	if repo := is.Repo(ctx, "/x"); repo != "" {
		t.Fatalf("repo = %q", repo)
	}
	if len(warnings) != 1 || warnings[0].Source != "github" || !strings.Contains(warnings[0].Message, "error connecting") || strings.Contains(warnings[0].Message, "second line") {
		t.Fatalf("warnings = %+v", warnings)
	}
	if is.Repo(ctx, "/x") != "" || len(warnings) != 1 {
		t.Errorf("an immediate retry ran gh again: warnings %+v", warnings)
	}

	gh.Repo = nil
	if is.CachedRepo("/x") != "" {
		t.Error("the failed lookup was cached as no repo")
	}
	if _, err := is.List(ctx, project.Project{Dir: "/x"}, true); err != nil {
		t.Fatal(err)
	}
	if repo := is.Repo(ctx, "/x"); repo != "acme/widgets" {
		t.Errorf("after gh worked again, repo = %q", repo)
	}
	if len(warnings) != 2 || warnings[1] != (warn.Warning{Source: "github"}) {
		t.Errorf("recovery was not announced: %+v", warnings)
	}
}

// GitHub says the same of a repository that is not there and of one the token may not see.
func TestARepoTheTokenCannotSeeIsWarnedAbout(t *testing.T) {
	t.Parallel()
	gh := &apptest.FakeGH{Repo: errors.New("gh repo: exit status 1: GraphQL: Could not resolve to a Repository with the name 'acme/widgets'. (repository)")}
	var got []warn.Warning
	is := issues.New(gh.Run, noThreads{}, agents.New(nil, nil), func(event string, payload any) {
		if w, ok := payload.(warn.Warning); ok && event == "warnings" {
			got = append(got, w)
		}
	})
	const want = "GitHub shows no repository with the name 'acme/widgets'. The token may not have access to it."
	if repo := is.Repo(t.Context(), "/x"); repo != "" || len(got) != 1 || got[0].Message != want {
		t.Errorf("repo = %q, warnings = %+v", repo, got)
	}
}

// A refresh asks gh for the repo again; the one it knows must not vanish from the project list meanwhile.
func TestRefreshKeepsTheKnownRepo(t *testing.T) {
	t.Parallel()
	gh := &apptest.FakeGH{}
	var repoCalls atomic.Int32
	asked, answer := make(chan struct{}), make(chan struct{})
	runner := func(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
		if name == "gh" && args[0] == "repo" && repoCalls.Add(1) == 2 {
			close(asked)
			<-answer
		}
		return gh.Run(ctx, dir, name, args...)
	}
	is := issues.New(runner, noThreads{}, agents.New(nil, nil), func(string, any) {})
	ctx, proj := context.Background(), project.Project{Dir: "/x"}
	if _, err := is.List(ctx, proj, false); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := is.List(ctx, proj, true)
		done <- err
	}()
	<-asked
	if repo := is.CachedRepo("/x"); repo != "acme/widgets" {
		t.Errorf("while gh was asked again, cached repo = %q", repo)
	}
	close(answer)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if repoCalls.Load() != 2 || gh.IssueCalls() != 2 {
		t.Errorf("gh repo view ran %d times, gh issue list %d times; want 2 and 2", repoCalls.Load(), gh.IssueCalls())
	}

	gh.Repo = errors.New("gh repo view: exit status 1: error connecting to api.github.com")
	if _, err := is.List(ctx, proj, true); err != nil {
		t.Fatal(err)
	}
	if repo := is.CachedRepo("/x"); repo != "acme/widgets" {
		t.Errorf("after a failed lookup, cached repo = %q", repo)
	}
	if repo := is.Repo(ctx, "/x"); repo != "acme/widgets" {
		t.Errorf("after a failed lookup, repo = %q", repo)
	}
}

func TestIssueDetail(t *testing.T) {
	t.Parallel()
	h := newHarness(t)

	got, err := h.IssueDetail(7)
	if err != nil {
		t.Fatal(err)
	}
	if got.Number != 7 || got.BodyHTML != "<h2>Description</h2>\n<p>Fix it.</p>" || len(got.Comments) != 1 {
		t.Fatalf("detail = %+v", got)
	}
	if c := got.Comments[0]; c.Author != "amy" || c.BodyHTML != "<p>Agreed.</p>" || c.CreatedAt != time.Date(2026, 9, 3, 10, 0, 0, 0, time.UTC).UnixMilli() {
		t.Errorf("comment = %+v", c)
	}
	if h.GH.Calls("api repos/{owner}/{repo}/issues/7 -H Accept: application/vnd.github.html+json") != 1 || h.GH.Calls("api repos/{owner}/{repo}/issues/7/comments") != 1 {
		t.Errorf("gh calls = %v", h.GH.CallLog())
	}

	empty, err := h.IssueDetail(11)
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(empty); string(raw) != `{"number":11,"bodyHTML":"","comments":[]}` {
		t.Errorf("empty issue json = %s", raw)
	}
	if h.GH.Calls("api repos/{owner}/{repo}/issues/11/comments") != 0 {
		t.Error("the comments of an issue without any were read")
	}

	if _, err := h.IssueDetail(999); err == nil || !strings.Contains(err.Error(), "#999") {
		t.Errorf("unknown issue: err = %v", err)
	}
}

func TestIssueMoves(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	got, err := h.Issues(false)
	if err != nil {
		t.Fatal(err)
	}
	moves := map[int][]string{}
	for _, is := range got {
		moves[is.Number] = is.Moves
	}
	want := map[int][]string{7: {"Plan"}, 8: {"Ready"}, 11: {"Ready", "Plan"}, 9: {"Ready", "Plan"}}
	for number, w := range want {
		if !slices.Equal(moves[number], w) {
			t.Errorf("moves of #%d = %v, want %v", number, moves[number], w)
		}
	}
	if raw, _ := json.Marshal(got[0]); !strings.Contains(string(raw), `"moves":["Plan"]`) {
		t.Errorf("issue 7 json = %s", raw)
	}
}

func TestMoveIssue(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		number  int
		section string
		wantGH  string
		wantErr string
	}{
		{"swap a label", 7, "Plan", "issue edit 7 --add-label needs-plan --remove-label ready", ""},
		{"from the section without labels", 11, "Ready", "issue edit 11 --add-label ready", ""},
		{"section not in its moves", 7, "Inbox", "", `issue #7 can not move to "Inbox"`},
		{"unknown section", 7, "Nope", "", `issue #7 can not move to "Nope"`},
		{"issue not open", 999, "Plan", "", "issue #999 is not open in this project"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			err := h.MoveIssue(tt.number, tt.section)
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				if n := h.GH.Calls("issue edit"); n != 0 {
					t.Errorf("gh issue edit ran %d times", n)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if n := h.GH.Calls(tt.wantGH); n != 1 {
				t.Errorf("%q ran %d times in %v", tt.wantGH, n, h.GH.CallLog())
			}
			if n := h.GH.IssueCalls(); n != 2 {
				t.Errorf("gh issue list ran %d times, want 2: the queue was not read again", n)
			}
		})
	}
}

func TestUndoMove(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		number  int
		section string
		wantGH  string
	}{
		{"swap of labels", 7, "Plan", "issue edit 7 --add-label ready --remove-label needs-plan"},
		{"move that only adds", 11, "Ready", "issue edit 11 --remove-label ready"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			if err := h.MoveIssue(tt.number, tt.section); err != nil {
				t.Fatal(err)
			}
			if err := h.UndoMove(tt.number); err != nil {
				t.Fatal(err)
			}
			if n := h.GH.Calls(tt.wantGH); n != 1 {
				t.Errorf("%q ran %d times in %v", tt.wantGH, n, h.GH.CallLog())
			}
			if n := h.GH.IssueCalls(); n != 3 {
				t.Errorf("gh issue list ran %d times, want 3", n)
			}
			if err := h.UndoMove(tt.number); err == nil || err.Error() != fmt.Sprintf("issue #%d has no move to undo", tt.number) {
				t.Errorf("second undo: err = %v", err)
			}
		})
	}

	t.Run("nothing remembered", func(t *testing.T) {
		h := newHarness(t)
		if err := h.UndoMove(7); err == nil || err.Error() != "issue #7 has no move to undo" {
			t.Errorf("err = %v", err)
		}
		if n := h.GH.Calls("issue edit"); n != 0 {
			t.Errorf("gh issue edit ran %d times", n)
		}
	})
}
