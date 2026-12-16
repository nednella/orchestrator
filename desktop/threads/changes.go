package threads

import (
	"cmp"
	"context"
	"strconv"
	"strings"

	"github.com/nednella/orchestrator/internal/thread"
)

// Changes are the lines a thread's folder changes against the nearest point its branch left: Base names that point,
// origin's default branch as "origin/<name>" or, for a child whose worktree started at its parent's commit, its parent's
// branch (the commit's first 7 characters when the parent has none). It is "" when the folder has nothing to compare
// with.
type Changes struct {
	Base    string `json:"base"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
}

// forkPoint is a ref a thread's branch may have left, and the name the row shows for it.
type forkPoint struct{ name, ref string }

// Changes counts the lines the thread's folder changes in tracked files, committed or not, since its branch left the
// nearest of its fork points, as they are locally; it fetches nothing. Every thread may have left origin's default
// branch. A child whose worktree orchestrator made at its parent's commit may also have left its parent's branch or that
// commit, so it leaves out its parent's lines, and once rebased onto the default branch it leaves out what landed there.
// A folder that is gone or no repository, and a failed git, give no Base.
func (s *Threads) Changes(id string) Changes {
	dir, err := s.threadFolder(id)
	if err != nil {
		return Changes{}
	}
	ctx := s.context()
	return s.life.changesFromNearest(ctx, dir, s.forkPoints(ctx, id, dir))
}

// forkPoints are the refs the thread's branch may have left, the default branch first, so it names a tie.
func (s *Threads) forkPoints(ctx context.Context, id, dir string) []forkPoint {
	main := "origin/" + s.life.mainBranch(ctx, dir)
	points := []forkPoint{{name: main, ref: main}}
	parent := s.ParentOf(id)
	if parent == "" {
		return points
	}
	// A worktree that started from a ref, as an issue's, is no stack on the parent's branch.
	w, found := s.made.Of(thread.ProjectKey(id), id)
	if !found || w.BaseOid == "" || w.Base != w.BaseOid {
		return points
	}
	s.mu.Lock()
	in, _ := s.infoOf(parent)
	s.mu.Unlock()
	if in.Branch != "" {
		points = append(points, forkPoint{name: in.Branch, ref: "refs/heads/" + in.Branch})
	}
	return append(points, forkPoint{name: cmp.Or(in.Branch, w.BaseOid[:7]), ref: w.BaseOid})
}

// changesFromNearest counts the lines dir changes since the merge base with HEAD that the fewest commits lead on from.
func (l *Lifecycle) changesFromNearest(ctx context.Context, dir string, points []forkPoint) Changes {
	var near forkPoint
	from, ahead := "", -1
	for _, p := range points {
		out, err := l.git(ctx, dir, "merge-base", p.ref, "HEAD")
		if err != nil {
			continue
		}
		base := strings.TrimSpace(string(out))
		out, err = l.git(ctx, dir, "rev-list", "--count", base+"..HEAD")
		if err != nil {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(string(out)))
		if err != nil || (ahead >= 0 && n >= ahead) {
			continue
		}
		near, from, ahead = p, base, n
	}
	if from == "" {
		return Changes{}
	}
	return l.changesFrom(ctx, dir, near.name, from)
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
