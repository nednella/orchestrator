package threads

import (
	"fmt"

	"github.com/nednella/orchestrator/internal/project"
)

// RenameBranch renames the branch the thread's start cut for it to name, and follows the new name as Track does. Only a
// branch no one had before the thread and that origin has no copy of is renamed, so no one else knows it by its old name.
func (s *Threads) RenameBranch(id, name string) error {
	proj, renamed, err := s.renameBranch(id, name)
	if err != nil || !renamed {
		return err
	}
	s.life.track(s.context(), id, proj, name)
	return nil
}

// renameBranch renames the branch and records the new name, and says whether there was anything to rename.
func (s *Threads) renameBranch(id, name string) (project.Project, bool, error) {
	// createMu keeps a start from taking the new name between the check and the record.
	s.createMu.Lock()
	defer s.createMu.Unlock()
	s.mu.Lock()
	in, found := s.liveInfo(id)
	var proj project.Project
	if found {
		proj, found = s.projectOf(in)
	}
	n := s.nums[id]
	s.mu.Unlock()
	if !found {
		return proj, false, fmt.Errorf("thread %q is not running", id)
	}
	if err := worksOnABranch(in); err != nil {
		return proj, false, err
	}
	switch {
	case in.Issue != "":
		return proj, false, fmt.Errorf("Thread %d keeps its issue's branch", n)
	case in.Branch == "":
		return proj, false, fmt.Errorf("Thread %d has no branch to rename", n)
	case in.Branch == name:
		return proj, false, nil
	case s.life.CleaningUp(id):
		return proj, false, fmt.Errorf("Thread %d is being cleaned up; rename its branch when that ends", n)
	}
	ctx := s.context()
	old := in.Branch
	w, ok := s.made.Of(proj.Key(), id)
	if !ok || w.Removed != 0 || w.Branch != old || !w.NewBranch {
		return proj, false, fmt.Errorf("orchestrator did not make %s, so it cannot rename it", old)
	}
	if s.life.hasRef(ctx, proj.Dir, "refs/remotes/origin/"+old) {
		return proj, false, fmt.Errorf("%s is on origin; rename it there and track the new name", old)
	}
	if err := s.mayName(ctx, proj, name); err != nil {
		return proj, false, err
	}
	if s.life.hasRef(ctx, proj.Dir, "refs/heads/"+name) || s.life.hasRef(ctx, proj.Dir, "refs/remotes/origin/"+name) {
		return proj, false, fmt.Errorf("A branch %s exists already", name)
	}
	if other, ok := s.threadOn(proj.Key(), name, id); ok {
		return proj, false, fmt.Errorf("Thread %d works on %s", other, name)
	}
	if _, err := s.life.git(ctx, w.Path, "branch", "-m", old, name); err != nil {
		return proj, false, fmt.Errorf("renaming %s to %s: %w", old, name, err)
	}
	if err := s.recordBranch(in, proj, name, true); err != nil {
		return proj, false, fmt.Errorf("recording the branch %s: %w", name, err)
	}
	return proj, true, nil
}

// branchOf is the branch of the live thread, "" when it has none. It takes mu.
func (s *Threads) branchOf(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	in, _ := s.liveInfo(id)
	return in.Branch
}
