package threads

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nednella/orchestrator/desktop/github"
	"github.com/nednella/orchestrator/internal/activity"
	"github.com/nednella/orchestrator/internal/agents"
	"github.com/nednella/orchestrator/internal/project"
	"github.com/nednella/orchestrator/internal/term"
	"github.com/nednella/orchestrator/internal/thread"
	"github.com/nednella/orchestrator/internal/tmuxtest"
)

func prJSON(state string, draft bool, rollup string, comments, reviews int) string {
	repeat := func(n int) string {
		return "[" + strings.TrimSuffix(strings.Repeat(`{"id":"x"},`, n), ",") + "]"
	}
	return fmt.Sprintf(`[{"number":12,"url":"https://github.com/acme/widgets/pull/12","state":%q,"isDraft":%v,"statusCheckRollup":%s,"comments":%s,"reviews":%s,"updatedAt":"2026-10-01T12:00:00Z"}]`,
		state, draft, rollup, repeat(comments), repeat(reviews))
}

func TestParsePR(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		data         string
		state, check string
		comments     int
	}{
		{"draft", prJSON("OPEN", true, "[]", 0, 0), "draft", "none", 0},
		{"open", prJSON("OPEN", false, "[]", 1, 2), "open", "none", 3},
		{"approval is not a review to address", strings.Replace(prJSON("OPEN", false, "[]", 1, 2), `[{"id":"x"},{"id":"x"}]`, `[{"state":"APPROVED"},{"state":"CHANGES_REQUESTED"}]`, 1), "open", "none", 2},
		{"the gh user's own comments and replies are not news", strings.Replace(strings.Replace(prJSON("OPEN", false, "[]", 1, 2), `[{"id":"x"},{"id":"x"}]`, `[{"author":{"login":"bot"},"state":"CHANGES_REQUESTED"},{"author":{"login":"me"},"state":"COMMENTED"}]`, 1), `[{"id":"x"}]`, `[{"author":{"login":"me"}}]`, 1), "open", "none", 1},
		{"merged", prJSON("MERGED", false, "[]", 0, 0), "merged", "none", 0},
		{"closed", prJSON("CLOSED", false, "[]", 0, 0), "closed", "none", 0},
		{"passing", prJSON("OPEN", false, `[{"status":"COMPLETED","conclusion":"SUCCESS"},{"status":"COMPLETED","conclusion":"SKIPPED"},{"state":"SUCCESS"}]`, 0, 0), "open", "passing", 0},
		{"pending", prJSON("OPEN", false, `[{"status":"COMPLETED","conclusion":"SUCCESS"},{"status":"IN_PROGRESS","conclusion":""}]`, 0, 0), "open", "pending", 0},
		{"failing wins", prJSON("OPEN", false, `[{"status":"IN_PROGRESS"},{"status":"COMPLETED","conclusion":"FAILURE"},{"status":"COMPLETED","conclusion":"SUCCESS"}]`, 0, 0), "open", "failing", 0},
		{"status context error", prJSON("OPEN", false, `[{"state":"ERROR"}]`, 0, 0), "open", "failing", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pr, err := parsePR([]byte(tt.data), "me")
			if err != nil || pr == nil {
				t.Fatalf("parsePR = %v, %v", pr, err)
			}
			if pr.State != tt.state || pr.Checks != tt.check || pr.Comments != tt.comments || pr.Number != 12 || pr.UpdatedAt == 0 {
				t.Errorf("pr = %+v", pr)
			}
		})
	}
	if pr, err := parsePR([]byte("[]"), "me"); pr != nil || err != nil {
		t.Errorf("no PR gave %v, %v", pr, err)
	}
	if _, err := parsePR([]byte("nope"), "me"); err == nil {
		t.Error("bad json accepted")
	}
}

func TestParsePRChecksAndTitle(t *testing.T) {
	t.Parallel()
	data := `[{"number":12,"title":"Show the status","url":"u","state":"OPEN","isDraft":false,"statusCheckRollup":[` +
		`{"name":"lint","status":"COMPLETED","conclusion":"FAILURE"},{"context":"ci/test","state":"ERROR"},` +
		`{"name":"build","status":"IN_PROGRESS"},{"name":"vet","status":"COMPLETED","conclusion":"SUCCESS"}],"comments":[],"reviews":[],"updatedAt":"2026-10-01T12:00:00Z"}]`
	pr, err := parsePR([]byte(data), "me")
	if err != nil {
		t.Fatal(err)
	}
	if pr.Title != "Show the status" || pr.Checks != "failing" || !slices.Equal(pr.FailedChecks, []string{"lint", "ci/test"}) || pr.RunningChecks != 1 || pr.PassedChecks != 1 {
		t.Errorf("pr = %+v", pr)
	}
	if pr, _ := parsePR([]byte(prJSON("OPEN", false, "[]", 0, 0)), "me"); pr.FailedChecks == nil {
		t.Error("no failing checks must be an empty list, not null")
	}
}

func TestVerdict(t *testing.T) {
	t.Parallel()
	by := func(login, state string) review {
		r := review{State: state}
		r.Author.Login = login
		return r
	}
	tests := []struct {
		name    string
		reviews []review
		want    string
	}{
		{"none", nil, ""},
		{"a comment", []review{by("a", "COMMENTED")}, "commented"},
		{"an approval", []review{by("a", "APPROVED")}, "approved"},
		{"a comment after an approval keeps it", []review{by("a", "APPROVED"), by("a", "COMMENTED")}, "approved"},
		{"changes by one reviewer win over another's approval", []review{by("a", "CHANGES_REQUESTED"), by("b", "APPROVED")}, "changes"},
		{"a reviewer's later approval replaces their changes", []review{by("a", "CHANGES_REQUESTED"), by("a", "APPROVED")}, "approved"},
		{"a dismissal undoes the approval", []review{by("a", "APPROVED"), by("a", "DISMISSED")}, ""},
		{"a pending review is not one", []review{by("a", "PENDING")}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := verdict(tt.reviews); got != tt.want {
				t.Errorf("verdict = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseWorktrees(t *testing.T) {
	t.Parallel()
	w := parseWorktrees("worktree /p\nHEAD abc\nbranch refs/heads/main\n\nworktree /p/trees/issue-7\nHEAD def\nbranch refs/heads/issue-7\n\nworktree /p/detached\nHEAD 123\ndetached\n")
	if w.main != "/p" || w.byBranch["issue-7"] != "/p/trees/issue-7" || w.byBranch["main"] != "/p" || len(w.byBranch) != 2 || !slices.Equal(w.detached, []string{"/p/detached"}) {
		t.Errorf("worktrees = %+v", w)
	}
}

type noActivity struct{}

func (noActivity) Record(string, activity.Event)              {}
func (noActivity) Since(string, string, func(activity.Event)) {}

func TestPollResultForAForgottenThreadIsDropped(t *testing.T) {
	t.Parallel()
	l := newLifecycle(nil, t.TempDir(), t.TempDir(), nil, noActivity{}, func(string, any) {})
	proj := project.Project{Name: "p"}
	for _, tt := range []struct {
		name   string
		forget bool
		want   bool
	}{{"forgotten", true, false}, {"kept", false, true}} {
		t.Run(tt.name, func(t *testing.T) {
			id := "p/" + tt.name
			if tt.forget {
				l.forget(id)
			}
			o := l.update(target{id: id, branch: "issue-7", proj: proj}, "", &PR{Number: 7, State: "open"})
			_, tracked := l.tracks[id]
			if tracked != tt.want || (!tt.want && o != (outcome{})) {
				t.Errorf("tracked %v, outcome %+v, want tracked %v", tracked, o, tt.want)
			}
		})
	}
}

func TestThreadGetsItsPRsCommandsAndOpenedAlert(t *testing.T) {
	t.Parallel()
	l := newLifecycle(nil, t.TempDir(), t.TempDir(), nil, noActivity{}, func(string, any) {})
	proj := project.Project{Name: "p"}
	tg := target{id: "p/a", proj: proj, branch: "x"}
	l.update(tg, "", &PR{Number: 7, State: "open"})
	if !l.opened(tg.id) {
		t.Error("the thread did not hear of its new PR")
	}
	if o := l.update(tg, "", &PR{Number: 7, State: "open", Comments: 1}); !strings.Contains(o.wake, "- 1 new comment or review") {
		t.Errorf("the thread got %q, want the comments update", o.wake)
	}
}

func TestReviewAfterACommentIsDeletedWakesTheThread(t *testing.T) {
	t.Parallel()
	l := newLifecycle(nil, t.TempDir(), t.TempDir(), nil, noActivity{}, func(string, any) {})
	proj := project.Project{Name: "p"}
	tg := target{id: "p/a", proj: proj, branch: "x"}
	for i, tt := range []struct {
		comments int
		want     bool
	}{{3, false}, {2, false}, {3, true}, {3, false}} {
		if o := l.update(tg, "", &PR{Number: 7, State: "open", Comments: tt.comments}); (o.wake != "") != tt.want {
			t.Errorf("fetch %d with %d comments woke with %q, want a wake %v", i, tt.comments, o.wake, tt.want)
		}
	}
}

func TestRemoveWorktreeRemovesOnlyTheThreadsOwn(t *testing.T) {
	t.Parallel()
	recordProjectFolder := func(t *testing.T, l *Lifecycle, dir string) {
		t.Helper()
		if err := l.threads.made.Add("p", Made{Path: dir, Branch: "issue-7", Thread: "p/t1"}); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".git", markerFile), []byte("p/t1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		name   string
		place  func(t *testing.T, l *Lifecycle, dir string) (projDir, path string)
		reason string
	}{
		{"the thread's own", func(t *testing.T, l *Lifecycle, dir string) (string, string) {
			return dir, madeTree(t, l, dir, "issue-7", "p/t1")
		}, ""},
		{"the project folder", func(t *testing.T, l *Lifecycle, dir string) (string, string) {
			recordProjectFolder(t, l, dir)
			return dir, dir
		}, "holds the project's own checkout, which orchestrator never removes"},
		{"the repo's checkout around a project in a folder of it", func(t *testing.T, l *Lifecycle, dir string) (string, string) {
			recordProjectFolder(t, l, dir)
			sub := filepath.Join(dir, "sub")
			if err := os.Mkdir(sub, 0o700); err != nil {
				t.Fatal(err)
			}
			return sub, dir
		}, "holds the project's own checkout, which orchestrator never removes"},
		{"a human's worktree at a path orchestrator removed", func(t *testing.T, l *Lifecycle, dir string) (string, string) {
			wt := madeTree(t, l, dir, "issue-7", "p/t1")
			gitT(t, dir, "worktree", "remove", wt)
			if err := l.threads.made.Removed("p", wt, time.Now()); err != nil {
				t.Fatal(err)
			}
			gitT(t, dir, "worktree", "add", wt, "issue-7")
			return dir, wt
		}, "is not the worktree orchestrator made for this thread"},
		{"another thread's", func(t *testing.T, l *Lifecycle, dir string) (string, string) {
			return dir, madeTree(t, l, dir, "issue-7", "p/t2")
		}, "is not the worktree orchestrator made for this thread"},
		{"the thread's own, once the thread woke", func(t *testing.T, l *Lifecycle, dir string) (string, string) {
			l.threads.info = append(l.threads.info, term.Info{Name: thread.Name{Project: "p", Token: "t1"}})
			return dir, madeTree(t, l, dir, "issue-7", "p/t1")
		}, "woke during the clean-up"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l, dir, _ := madeRepo(t)
			l.threads.tmux, l.threads.closeTerm = testTmux(t), func(string) {}
			projDir, path := tt.place(t, l, dir)
			ran := filepath.Join(t.TempDir(), "ran")
			l.removeCommand = fmt.Sprintf("echo {worktree} >> %q && ", ran) + removeCommand
			proj := project.Project{Name: "p", Dir: projDir}
			plan := cleanupPlan{branchPlan: branchPlan{branch: "issue-7", worktree: path, made: true}, force: true}
			removed, reason := l.removeWorktree(t.Context(), target{id: "p/t1", branch: "issue-7", proj: proj}, &plan)
			if tt.reason == "" {
				if reason != "" || !slices.Equal(removed, []string{"worktree " + path}) || !gone(path) {
					t.Errorf("removed %q, reason %q, folder gone %v", removed, reason, gone(path))
				}
				return
			}
			if !strings.Contains(reason, tt.reason) || len(removed) != 0 {
				t.Errorf("removed %q, reason %q, want %q", removed, reason, tt.reason)
			}
			if _, err := os.Stat(ran); err == nil {
				t.Error("the clean-up command ran")
			}
			if _, err := os.Stat(filepath.Join(path, "README")); err != nil {
				t.Errorf("the folder is not there: %v", err)
			}
		})
	}
}

// testTmux is a tmux server on a private socket, stopped when the test ends.
func testTmux(t *testing.T) *term.Tmux {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	socket := fmt.Sprintf("orctest-life-%d-%d", os.Getpid(), rand.Uint32())
	t.Cleanup(func() { tmuxtest.Stop(socket) })
	tmux, err := term.NewTmux(socket, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return tmux
}

// openWindows is a browser with a window open for every thread; closed lists the windows it closed.
type openWindows struct {
	fakeBrowsers
	closed *[]string
}

func (w openWindows) Has(string) bool                    { return true }
func (w openWindows) Close(_ context.Context, id string) { *w.closed = append(*w.closed, id) }

func TestThreadThatWakesDuringTheCleanupKeepsWhatIsLeft(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		removed bool
	}{{"no worktree orchestrator made", false}, {"a worktree orchestrator removed", true}} {
		t.Run(tt.name, func(t *testing.T) {
			l, dir, _ := madeRepo(t)
			name := thread.Name{Project: "p", Token: "abcdefgh"}
			id := name.String()
			if tt.removed {
				wt := madeTree(t, l, dir, "issue-7", id)
				gitT(t, dir, "worktree", "remove", wt)
				if err := l.threads.made.Removed("p", wt, time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			var closed []string
			l.threads.browsers = openWindows{closed: &closed}
			tmp := l.threads.tmpDir(name)
			if err := os.MkdirAll(tmp, 0o700); err != nil {
				t.Fatal(err)
			}
			l.threads.nums[id] = 3
			// The clean-up read the thread as settled; it has woken since.
			l.threads.info = append(l.threads.info, term.Info{Name: name, Branch: "issue-7", Path: dir})

			removed, reason := l.removeAll(t.Context(), target{id: id, branch: "issue-7", proj: project.Project{Name: "p", Dir: dir}, ended: true}, nil, false)
			if reason != "Thread 3 woke during the clean-up" || len(removed) != 0 {
				t.Errorf("removed %q, reason %q", removed, reason)
			}
			if _, err := os.Stat(tmp); err != nil || len(closed) != 0 {
				t.Errorf("temp folder: %v; windows closed %q", err, closed)
			}
		})
	}
}

type noGitHub struct{}

func (noGitHub) Grant(context.Context, string, string) error { return nil }
func (noGitHub) Granted(string) bool                         { return true }
func (noGitHub) Way(string) github.Way                       { return github.Way{} }
func (noGitHub) Revoke(string)                               {}

type noEvidence struct{}

func (noEvidence) Count(string) int { return 0 }
func (noEvidence) Purge(string) int { return 0 }

// asleepAndKept is an app with one asleep thread whose clean-up the checks kept after its PR merged. The thread has no
// worktree orchestrator made, so a clean-up that goes on runs no git, and every command fails.
func asleepAndKept(t *testing.T) (*Threads, thread.Name) {
	t.Helper()
	dir := t.TempDir()
	proj := project.Project{Name: "p", Dir: dir}
	noCommands := func(context.Context, string, string, ...string) ([]byte, error) {
		return nil, errors.New("this test runs no commands")
	}
	s := New(Options{Agents: agents.New(nil, nil), LocalDir: t.TempDir(), StateDir: t.TempDir(), Run: noCommands, Projects: fixedProjects{proj}, Current: proj, Activity: noActivity{}, Browsers: fakeBrowsers{}, Evidence: noEvidence{}, GitHub: noGitHub{}, Emit: func(string, any) {}})
	name := thread.Name{Project: "p", Token: "abcdefgh"}
	id := name.String()
	s.nums[id] = 3
	s.ended[id] = &endedThread{info: term.Info{Name: name, Branch: "issue-7", Path: dir}}
	s.life.tracks[id] = &track{branch: "issue-7", cleanup: "blocked", reason: "a shell is open in this worktree", pr: &PR{Number: 12, State: "merged"}}
	return s, name
}

func TestSweptCleanupStopsForADeleteOrAWake(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		mark func(s *Threads, id string)
		err  string
	}{
		{"nothing else runs", func(*Threads, string) {}, ""},
		{"a delete runs", func(s *Threads, id string) { s.deleting[id] = true }, "Thread 3 is being deleted"},
		{"a wake runs", func(s *Threads, id string) { s.waking[id] = make(chan struct{}) }, "Thread 3 is waking; clean it up once it runs"},
		{"the thread runs again", func(s *Threads, id string) {
			s.info = append(s.info, s.ended[id].info) // a wake that ended after the sweep read the thread as asleep
		}, "Thread 3 runs again"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, name := asleepAndKept(t)
			id := name.String()
			tt.mark(s, id)
			_, _, err := s.life.cleanupNow(t.Context(), id, false, bySweep)
			if tt.err == "" {
				if err != nil || s.life.fields(id).cleanup != "" || len(s.life.Cleanups("p")) != 1 {
					t.Errorf("err %v, cleanup %q, log %+v; want the clean-up done", err, s.life.fields(id).cleanup, s.life.Cleanups("p"))
				}
				return
			}
			f := s.life.fields(id)
			if err == nil || err.Error() != tt.err || f.cleanup != "blocked" || f.reason != "a shell is open in this worktree" || len(s.life.Cleanups("p")) != 0 {
				t.Errorf("err %v, cleanup %q (%q), log %+v; want %q and the kept clean-up as it was", err, f.cleanup, f.reason, s.life.Cleanups("p"), tt.err)
			}
		})
	}
}

func TestNewShellIsRefusedWhileItsThreadIsDeleted(t *testing.T) {
	t.Parallel()
	s, name := asleepAndKept(t)
	s.deleting[name.String()] = true
	if _, err := s.NewShell(name.String()); err == nil || err.Error() != "Thread 3 is being deleted; open a shell when that ends" {
		t.Errorf("shell = %v, want it refused while the delete runs, which needs the worktree free of shells", err)
	}
}

func TestWakeIsRefusedWhileACleanupRuns(t *testing.T) {
	t.Parallel()
	s, name := asleepAndKept(t)
	id := name.String()
	s.life.tracks[id].cleanup = "pending"
	if _, err := s.startAgain(name, ""); err == nil || err.Error() != "Thread 3 is being cleaned up; wake it when that ends" {
		t.Errorf("wake = %v, want it refused while the clean-up runs", err)
	}
	if s.waking[id] != nil {
		t.Error("the refused wake left its mark, so no clean-up could start")
	}
}

func TestSweepLeavesAThreadBeingDeleted(t *testing.T) {
	t.Parallel()
	s, name := asleepAndKept(t)
	id := name.String()
	s.deleting[id] = true
	s.life.sweep(t.Context())
	s.life.cleanups.Wait()
	if f := s.life.fields(id); f.cleanup != "blocked" || len(s.life.Cleanups("p")) != 0 {
		t.Errorf("cleanup %q, log %+v; want the kept clean-up left as it was", f.cleanup, s.life.Cleanups("p"))
	}
}

func TestNoSweepRunsWhenItIsOff(t *testing.T) {
	t.Parallel()
	s, name := asleepAndKept(t)
	s.SetCleanupSweep(0)
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	s.life.Run(ctx)
	s.life.cleanups.Wait()
	if f := s.life.fields(name.String()); f.cleanup != "blocked" || len(s.life.Cleanups("p")) != 0 {
		t.Errorf("cleanup %q, log %+v; want the kept clean-up left as it was", f.cleanup, s.life.Cleanups("p"))
	}
}

func TestNudgeListsEveryNewEventInOneUpdate(t *testing.T) {
	t.Parallel()
	const url = "https://github.com/acme/widgets/pull/7"
	update := func(events ...string) string {
		return "Update on PR #7 (" + url + "):\n" + strings.Join(events, "\n") + "\n\nRead each item with gh"
	}
	tests := []struct {
		name  string
		first PR
		next  PR
		want  string
		kinds []string
	}{
		{"one comment", PR{}, PR{Comments: 1}, update("- 1 new comment or review"), []string{activity.Review}},
		{"several comments", PR{}, PR{Comments: 3}, update("- 3 new comments or reviews"), []string{activity.Review}},
		{"failing checks name the commit and the checks", PR{}, PR{Checks: "failing", HeadOid: "0123456789abcdef", FailedChecks: []string{"lint", "ci/test"}},
			update("- Checks failed on 0123456: lint, ci/test"), []string{activity.Checks}},
		{"failing checks of an unknown commit", PR{}, PR{Checks: "failing", FailedChecks: []string{"lint"}}, update("- Checks failed on unknown: lint"), []string{activity.Checks}},
		{"a conflict", PR{}, PR{Conflicting: true, HeadOid: "abc"}, update("- The branch conflicts with its base branch"), []string{activity.Conflict}},
		{"all three at once", PR{}, PR{Comments: 2, Checks: "failing", HeadOid: "abc", FailedChecks: []string{"lint"}, Conflicting: true},
			update("- 2 new comments or reviews", "- Checks failed on abc: lint", "- The branch conflicts with its base branch"),
			[]string{activity.Review, activity.Checks, activity.Conflict}},
		{"comments on a draft are seen and not sent", PR{State: "draft"}, PR{State: "draft", Comments: 2}, "", nil},
		{"checks on a draft are sent", PR{State: "draft"}, PR{State: "draft", Checks: "failing", HeadOid: "abc", FailedChecks: []string{"lint"}}, update("- Checks failed on abc: lint"), []string{activity.Checks}},
		{"nothing new", PR{Comments: 2}, PR{Comments: 2}, "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			l := newLifecycle(nil, t.TempDir(), t.TempDir(), nil, noActivity{}, func(string, any) {})
			proj := project.Project{Name: "p"}
			tt.first.Number, tt.first.URL, tt.next.Number, tt.next.URL = 7, url, 7, url
			l.mu.Lock()
			defer l.mu.Unlock()
			l.nudgeFor(proj, &tt.first)
			got, kinds := l.nudgeFor(proj, &tt.next)
			if tt.want == "" && got != "" || tt.want != "" && !strings.HasPrefix(got, tt.want) {
				t.Errorf("update = %q, want it to start with %q", got, tt.want)
			}
			if !slices.Equal(kinds, tt.kinds) {
				t.Errorf("kinds = %v, want %v", kinds, tt.kinds)
			}
			if again, kinds := l.nudgeFor(proj, &tt.next); again != "" || kinds != nil {
				t.Errorf("the same news came again: %q, %v", again, kinds)
			}
		})
	}
}

// removedEmptyTree is a worktree orchestrator made for the thread id on a new branch from dir's HEAD, which a clean-up
// has just removed, and the plan of that clean-up, which runs for family.
func removedEmptyTree(t *testing.T, l *Lifecycle, dir, branch, id string, family []string) cleanupPlan {
	t.Helper()
	wt := filepath.Join(dir, "trees", branch)
	gitT(t, dir, "worktree", "add", "-b", branch, wt)
	w := Made{Path: wt, Branch: branch, Base: "main", BaseOid: gitT(t, dir, "rev-parse", "HEAD"), Thread: id, Created: time.Now().UnixMilli(), NewBranch: true}
	if err := l.threads.made.Add("p", w); err != nil {
		t.Fatal(err)
	}
	gitT(t, dir, "worktree", "remove", wt)
	if err := l.threads.made.Removed("p", wt, time.Now()); err != nil {
		t.Fatal(err)
	}
	return cleanupPlan{branchPlan: branchPlan{branch: branch, worktree: wt, made: true}, family: family}
}

func TestDropEmptyBranchKeepsABranchThatMoved(t *testing.T) {
	t.Parallel()
	l, dir, _ := madeRepo(t)
	id := "p/abcdefgh"
	p := removedEmptyTree(t, l, dir, "thread-abcdefgh", id, []string{id})
	moved := gitT(t, dir, "commit-tree", "HEAD^{tree}", "-p", "HEAD", "-m", "work")
	gitT(t, dir, "update-ref", "refs/heads/thread-abcdefgh", moved)

	removed, reason := l.dropEmptyBranch(t.Context(), target{id: id, branch: "thread-abcdefgh", proj: project.Project{Name: "p", Dir: dir}, ended: true}, &p)
	if len(removed) != 0 || reason != "" {
		t.Errorf("removed %q, reason %q; want nothing", removed, reason)
	}
	if got := gitT(t, dir, "rev-parse", "refs/heads/thread-abcdefgh"); got != moved {
		t.Errorf("the branch is at %q, want %s", got, moved)
	}
}

func TestDropEmptyBranchOnlyForADeletesEmptyBranch(t *testing.T) {
	t.Parallel()
	const id, branch = "p/abcdefgh", "thread-abcdefgh"
	for _, tt := range []struct {
		name   string
		family []string
		change func(t *testing.T, dir string)
		goes   bool
	}{
		{"an empty branch of a delete", []string{id}, func(*testing.T, string) {}, true},
		{"a clean-up that is no delete's", nil, func(*testing.T, string) {}, false},
		{"a branch origin has", []string{id}, func(t *testing.T, dir string) {
			gitT(t, dir, "update-ref", "refs/remotes/origin/"+branch, "HEAD")
		}, false},
		{"a branch another worktree has checked out", []string{id}, func(t *testing.T, dir string) {
			gitT(t, dir, "worktree", "add", filepath.Join(dir, "trees", "other"), branch)
		}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			l, dir, _ := madeRepo(t)
			p := removedEmptyTree(t, l, dir, branch, id, tt.family)
			tt.change(t, dir)

			removed, reason := l.dropEmptyBranch(t.Context(), target{id: id, branch: branch, proj: project.Project{Name: "p", Dir: dir}, ended: true}, &p)
			var want []string
			if tt.goes {
				want = []string{"branch " + branch}
			}
			if !slices.Equal(removed, want) || reason != "" {
				t.Errorf("removed %q, reason %q; want %q", removed, reason, want)
			}
			if there := gitT(t, dir, "branch", "--list", branch) != ""; there == tt.goes {
				t.Errorf("the branch there %v, want %v", there, !tt.goes)
			}
		})
	}
}

// A fine-grained token cannot read checks, and gh then gives nothing of the pull request.
func TestAPullRequestShowsWithoutChecksTheTokenCannotRead(t *testing.T) {
	var fields []string
	gh := func(_ context.Context, _, _ string, args ...string) ([]byte, error) {
		if args[0] == "api" {
			return []byte("me"), nil
		}
		asked := args[slices.Index(args, "--json")+1]
		fields = append(fields, asked)
		if strings.Contains(asked, "statusCheckRollup") {
			return nil, errors.New("gh pr: exit status 1: GraphQL: Resource not accessible by personal access token (repository.pullRequests.nodes.0.statusCheckRollup)")
		}
		return []byte(`[{"number":12,"url":"u","state":"OPEN"}]`), nil
	}
	l := newLifecycle(gh, t.TempDir(), t.TempDir(), newThreads(Options{Agents: agents.New(nil, nil), LocalDir: t.TempDir(), Projects: noProjects{}}), noActivity{}, func(string, any) {})
	pr, err := l.findPR(t.Context(), t.TempDir(), "b")
	if err != nil || pr == nil || pr.Number != 12 || pr.Checks != "none" || len(fields) != 2 {
		t.Errorf("findPR = %+v, %v after %q", pr, err, fields)
	}
}
