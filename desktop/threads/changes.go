package threads

import (
	"cmp"
	"context"
	"strconv"
	"strings"

	"github.com/nednella/orchestrator/internal/thread"
)

// Changes are the lines a thread's folder changes against what it started from: Base is origin's default branch as
// "origin/<name>", or, for a child whose worktree started at its parent's commit and whose HEAD still has that commit
// in its history, its parent's branch (the commit's first 7 characters when the parent has none). It is "" when the
// folder has nothing to compare with.
type Changes struct {
	Base    string `json:"base"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
}

// Changes counts the lines the thread's folder changes in tracked files, committed or not, since its branch left
// origin's default branch, as that is locally; it fetches nothing. A child whose worktree orchestrator made counts
// from the commit that worktree started at while that commit is still in its history, so it leaves out its parent's
// lines; a child whose worktree started from a branch, as an issue's, counts as any thread. A folder that is gone or
// no repository, and a failed git, give no Base.
func (s *Threads) Changes(id string) Changes {
	dir, err := s.threadFolder(id)
	if err != nil {
		return Changes{}
	}
	ctx := s.context()
	if base, label, ok := s.childStart(ctx, id, dir); ok {
		return s.life.changesFrom(ctx, dir, label, base)
	}
	return s.life.changes(ctx, dir)
}

// childStart is the parent's commit the child's own worktree started at and the name to show for it, when the child's
// HEAD still has that commit in its history. A worktree that started from a ref has Base the ref, not the commit.
func (s *Threads) childStart(ctx context.Context, id, dir string) (oid, label string, ok bool) {
	parent := s.ParentOf(id)
	if parent == "" {
		return "", "", false
	}
	w, found := s.made.Of(thread.ProjectKey(id), id)
	if !found || w.BaseOid == "" || w.Base != w.BaseOid {
		return "", "", false
	}
	if _, err := s.life.git(ctx, dir, "merge-base", "--is-ancestor", w.BaseOid, "HEAD"); err != nil {
		return "", "", false
	}
	s.mu.Lock()
	in, _ := s.infoOf(parent)
	s.mu.Unlock()
	return w.BaseOid, cmp.Or(in.Branch, w.BaseOid[:7]), true
}

func (l *Lifecycle) changes(ctx context.Context, dir string) Changes {
	base := "origin/" + l.mainBranch(ctx, dir)
	fork, err := l.git(ctx, dir, "merge-base", base, "HEAD")
	if err != nil {
		return Changes{}
	}
	return l.changesFrom(ctx, dir, base, strings.TrimSpace(string(fork)))
}

// changesFrom counts the lines dir changes since the commit from, and names that point base.
func (l *Lifecycle) changesFrom(ctx context.Context, dir, base, from string) Changes {
	out, err := l.git(ctx, dir, "diff", "--numstat", from)
	if err != nil {
		return Changes{}
	}
	got := Changes{Base: base}
	for line := range strings.SplitSeq(string(out), "\n") {
		added, rest, _ := strings.Cut(line, "\t")
		removed, _, _ := strings.Cut(rest, "\t")
		a, errA := strconv.Atoi(added)
		r, errR := strconv.Atoi(removed)
		if errA == nil && errR == nil {
			got.Added += a
			got.Removed += r
		}
	}
	return got
}
