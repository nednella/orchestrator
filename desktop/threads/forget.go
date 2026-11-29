package threads

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"slices"

	"github.com/nednella/orchestrator/internal/project"
	"github.com/nednella/orchestrator/internal/thread"
)

// Forget deletes every thread of the project with key, as a Delete without the worktree does, closes the project's
// shells and takes the project out of the config, last, so a refusal leaves it whole. Its worktrees and branches stay.
// A child of one of its threads that runs in another project stays too. Forget is refused for the only project, and
// while a clean-up or a delete of one of its threads runs.
//
// Forget returns the current project, another one when the project was current, as soon as the project and its threads
// are off the list. The rest runs on a goroutine of its own, which a quit waits for as for a delete: each thread
// deleted is told with delete:done, and the end with forget:done, or with forget:refused, which brings the project
// back with the threads that are left.
func (s *Threads) Forget(key string) (project.Project, error) {
	ids, current, err := s.beginForget(key)
	if err != nil {
		return project.Project{}, err
	}
	s.deletes.Add(1)
	go func() {
		defer s.deletes.Done()
		_ = s.forget(key, ids)
	}()
	return current, nil
}

// ForgetAndWait is Forget that returns once the project is gone, with the refusal when it is not.
func (s *Threads) ForgetAndWait(key string) (project.Project, error) {
	ids, current, err := s.beginForget(key)
	if err != nil {
		return project.Project{}, err
	}
	return current, s.forget(key, ids)
}

// forget is finishForget, told to the front end.
func (s *Threads) forget(key string, ids []string) error {
	if err := s.finishForget(key, ids); err != nil {
		s.emit("forget:refused", map[string]string{"project": key, "error": err.Error()})
		return err
	}
	s.emit("forget:done", map[string]string{"project": key})
	return nil
}

// beginForget takes the project and its threads into the forget and off the list, and makes another project current
// when it was. It takes childMu and createMu, as startDelete does, so no thread of the project starts once its
// threads are counted.
func (s *Threads) beginForget(key string) ([]string, project.Project, error) {
	s.childMu.Lock()
	defer s.childMu.Unlock()
	s.createMu.Lock()
	defer s.createMu.Unlock()
	ids, gone, next, err := s.markForgetting(key)
	if err != nil {
		return nil, project.Project{}, err
	}
	for _, id := range ids {
		if s.life.CleaningUp(id) {
			s.endForget(key, ids)
			return nil, project.Project{}, fmt.Errorf("Thread %d is being cleaned up; forget the project when that ends", s.Number(id))
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Set only now, so the project stays on the rail until the forget is sure to begin.
	s.forgetting[key] = gone.Name
	// A start listed while the clean-ups were looked at goes too: being new, it has no clean-up or delete to wait for.
	for _, id := range s.threadsOf(key) {
		if !slices.Contains(ids, id) {
			s.deleting[id] = true
			ids = append(ids, id)
		}
	}
	ended := make(chan struct{})
	for _, id := range ids {
		s.hidden[id] = true
		s.deleteWait[id] = ended
	}
	if s.project.Key() == key {
		s.project = next
	}
	s.sync()
	return ids, s.project, nil
}

// markForgetting is beginForget's checks and marks, under mu: each thread of the project gone is marked as being
// deleted, side chats too. next is the project that becomes current when gone is.
func (s *Threads) markForgetting(key string) (ids []string, gone, next project.Project, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if name, ok := s.forgetting[key]; ok {
		return nil, project.Project{}, project.Project{}, fmt.Errorf("Project %s is being forgotten", name)
	}
	projs := s.projects()
	i := slices.IndexFunc(projs, func(p project.Project) bool { return p.Key() == key })
	switch {
	case i < 0:
		return nil, project.Project{}, project.Project{}, fmt.Errorf("No project %q", key)
	case len(projs) < 2:
		return nil, project.Project{}, project.Project{}, fmt.Errorf("%s is the only project", projs[i].Name)
	}
	ids = s.threadsOf(key)
	for _, id := range ids {
		if s.deleting[id] {
			return nil, project.Project{}, project.Project{}, fmt.Errorf("Thread %d is being deleted", s.nums[id])
		}
	}
	for _, id := range ids {
		s.deleting[id] = true
	}
	next = projs[0]
	if i == 0 {
		next = projs[1]
	}
	return ids, projs[i], next, nil
}

// threadsOf are the threads of the project key, live, starting or asleep, that are not deleted. It needs mu.
func (s *Threads) threadsOf(key string) []string {
	var ids []string
	for _, in := range s.info {
		if in.Name.Project == key {
			ids = append(ids, in.Name.String())
		}
	}
	for id, e := range s.ended {
		if e.info.Name.Project == key && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return slices.DeleteFunc(ids, func(id string) bool { return s.deleted[id] })
}

// endForget takes off the marks beginForget put on the project and its threads. It takes mu.
func (s *Threads) endForget(key string, ids []string) {
	s.endDelete(ids)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.forgetting, key)
	s.sync()
}

// finishForget is the rest of a forget: the stops, the deletes, the shells and the config. It puts the rows that are
// left back when it fails.
func (s *Threads) finishForget(key string, ids []string) (err error) {
	defer s.endForget(key, ids)
	defer func() {
		if r := recover(); r != nil {
			log.Printf("orchestrator: forgetting project %s failed: %v\n%s", key, r, debug.Stack())
			err = errors.New("Forgetting the project failed unexpectedly")
		}
		if err != nil {
			s.unhide(ids)
		}
	}()
	s.mu.Lock()
	depth := map[string]int{}
	for _, id := range ids {
		depth[id] = s.depthOf(id)
		// A side chat has no parent: it counts one below the thread it forks, as a Delete takes it first.
		if in, _ := s.infoOf(id); in.Side {
			depth[id] = s.depthOf(in.Fork) + 1
		}
	}
	s.mu.Unlock()
	// A child goes before its parent, so none is left without the parent that reaches it.
	slices.SortStableFunc(ids, func(a, b string) int { return cmp.Compare(depth[b], depth[a]) })
	// stopped is the thread this forget has put to sleep last, so an error after that says it is asleep now.
	stopped := ""
	for _, id := range ids {
		took, err := s.abortStart(id, false)
		if err != nil {
			return err
		}
		if !took {
			settled, err := s.remove(id)
			if settled {
				stopped = id
			}
			if err != nil {
				return s.asleepNow(err, stopped)
			}
		}
		s.emit("delete:done", map[string]string{"id": id, "project": key})
	}
	s.closeShellsOf(key)
	if err := s.configured.Remove(key); err != nil {
		return fmt.Errorf("removing the project from the config: %w", err)
	}
	return nil
}

// closeShellsOf closes every shell of the project key. A shell it cannot stop is logged and left running.
func (s *Threads) closeShellsOf(key string) {
	s.shellMu.Lock()
	defer s.shellMu.Unlock()
	s.mu.Lock()
	var names []thread.Name
	for _, sh := range s.shells {
		if sh.Name.Project == key {
			names = append(names, sh.Name)
		}
	}
	s.mu.Unlock()
	for _, name := range names {
		if err := s.stopShell(name); err != nil {
			log.Printf("orchestrator: closing shell %s of forgotten project %s: %v", name, key, err)
		}
	}
}
