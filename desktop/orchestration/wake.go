package orchestration

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/nednella/orchestrator/desktop/threads"
	chatlog "github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/prompts"
)

const (
	// reportTick is how often a result in hand looks again at the wait it may go by.
	reportTick = 100 * time.Millisecond
	// defaultRetryFirst and retryMost are the first and the longest pause before a result the parent could not take
	// goes again.
	defaultRetryFirst = time.Second
	retryMost         = time.Minute
)

// report is a child's turn_end, its exit when it was put to sleep, or the quiet end of its last task, at the seq end,
// which may give its parent the child's result. tasksOver says that it is the end of the task, waited says that the
// parent's wait on the child was in flight then, and so gives the parent the result.
type report struct {
	child, parent string
	end           int64
	tasksOver     bool
	waited        bool
	turn          *turn // the child's last turn, when it was read from its log already
}

// ChildTurnEnded hears of each turn_end a thread's follower takes, and of the exit when the thread settles. When the
// thread is a child and its turn is over, as a wait counts it, or it was put to sleep in the middle of one, the result
// goes to its parent once: by the parent's wait on it when one is in flight, else as a message from the child that
// wakes a parent that sleeps. Then the child goes to sleep, unless a task
// of its own still runs in the background; a later message wakes it, and each later turn's result goes to the parent
// as a later one. The end of that task runs a later turn, but for an agent that starts none, whose quiet task_end puts
// the child to sleep. A turn that a thread stopped, as stop does, gives none: the stop answered that thread. It runs on the
// follower, so it looks only at the wait here and gives the result in a goroutine of its own, one child at a time, in
// order.
func (c *Commands) ChildTurnEnded(id string, e chatlog.Event) {
	parent := c.threads.ParentOf(id)
	if parent == "" || e.Seq <= c.threads.Reported(id) {
		return
	}
	c.queue(report{child: id, parent: parent, end: e.Seq, tasksOver: e.Kind == chatlog.KindTaskEnd})
}

// queue gives r in a goroutine of its own, after the result in hand for the same child.
func (c *Commands) queue(r report) {
	id := r.child
	r.waited = c.Waits(r.parent, id) || c.givenByWait(waitOn{r.parent, id}, r.end)
	c.reportMu.Lock()
	defer c.reportMu.Unlock()
	if c.reporting[id] {
		c.reportNext[id] = r
		return
	}
	c.reporting[id] = true
	go c.reportAll(r)
}

// ChildSlept hears that the thread id stopped running, or was found asleep as the app started. A child put to sleep
// before its follower took the exit, or while the app was closed, gives its result as ChildTurnEnded would; one whose
// result went already gives nothing. It reads the child's log once, and only a result still to give takes a goroutine.
func (c *Commands) ChildSlept(id string) {
	parent := c.threads.ParentOf(id)
	if parent == "" {
		return
	}
	ch, err := c.threads.ChatOf(id)
	if err != nil || ch.Live || ch.Deleting {
		return
	}
	t := c.turnOf(ch)
	if end := t.result(); end > c.threads.Reported(id) {
		c.queue(report{child: id, parent: parent, end: end, turn: &t})
	}
}

// reportAll gives the result r, then each next one that came for the same child meanwhile. Only the latest counts: a
// turn that ended before another one is over is no result.
func (c *Commands) reportAll(r report) {
	for {
		c.give(r)
		c.reportMu.Lock()
		next, ok := c.reportNext[r.child]
		delete(c.reportNext, r.child)
		if !ok {
			delete(c.reporting, r.child)
			c.reportMu.Unlock()
			return
		}
		c.reportMu.Unlock()
		r = next
	}
}

// give gives the child's result to its parent, records it given and puts the child to sleep. It gives nothing while
// the child's last turn has no result, or one that went already, after which only the end of the last task puts the
// child to sleep.
func (c *Commands) give(r report) {
	ctx := c.ctx()
	ch, err := c.threads.ChatOf(r.child)
	if err != nil || ch.Deleting {
		return
	}
	var t turn
	if r.turn != nil {
		t = *r.turn
	} else {
		t = c.turnOf(ch)
	}
	end := t.result()
	asleep := end != t.end
	went := end <= c.threads.Reported(r.child)
	switch {
	case end == 0 || went && !r.tasksOver || c.threads.HoldsTold(r.child):
		return
	case !asleep && (!t.ended || t.asks):
		return
	case !asleep && t.outcome == outcomeStopped && t.stopper != "":
		return
	}
	if !went && !c.giveResult(ctx, r, t, end) {
		return
	}
	if t.open > 0 || asleep {
		return
	}
	if now, err := c.threads.ChatOf(r.child); err != nil || !now.Live {
		return
	}
	// A message that came for the child while its result went keeps it awake for the turn it starts.
	if _, err := c.threads.SettleIdle(r.child); err != nil {
		log.Printf("orchestrator: child %s did not go to sleep once its result went: %v", r.child, err)
	}
}

// giveResult gives the parent the child's result, which the seq end ends, and records it given. It says whether the
// parent has it.
func (c *Commands) giveResult(ctx context.Context, r report, t turn, end int64) bool {
	w := waitOn{r.parent, r.child}
	given := r.waited && c.waitGets(ctx, w, end)
	if ctx.Err() != nil {
		return false
	}
	if !given && c.claim(w, end, false) {
		later := c.threads.Reported(r.child) > 0
		text := threads.FromApp(prompts.ChildDone(c.threads.Title(r.child), r.child, outcomeText(t, end != t.end), t.reply, c.notesOf(r.child, t), later))
		if !c.sendResult(ctx, w, threads.Told{From: r.child, Text: text, Body: t.reply, Result: true}) {
			return false
		}
	}
	if err := c.threads.SetReported(r.child, end); err != nil {
		log.Printf("orchestrator: %v", err)
	}
	return true
}

// waitGets says whether the wait w took the child's result that the seq end ends: it waits while the wait lasts, and
// says no once it no longer does without it, or ctx ends.
func (c *Commands) waitGets(ctx context.Context, w waitOn, end int64) bool {
	tick := time.NewTicker(reportTick)
	defer tick.Stop()
	for {
		if c.givenByWait(w, end) {
			return true
		}
		if !c.Waits(w.waiter, w.thread) {
			return c.givenByWait(w, end)
		}
		select {
		case <-ctx.Done():
			return false
		case <-tick.C:
		}
	}
}

// sendResult tells the parent its child's result m until the parent takes it, and says whether it did: false once the
// parent or the child is gone, or ctx ends. A message held for the parent counts once it goes; one a stop of the parent kept goes at
// the parent's next turn, as the threads hold it. One the parent could not take, as when its wake was refused, goes
// again after a pause that doubles up to a minute.
func (c *Commands) sendResult(ctx context.Context, w waitOn, m threads.Told) bool {
	pause := c.retryFirst
	for {
		done := make(chan error, 1)
		m.Done = done
		id, err := c.threads.Tell(w.waiter, m)
		if err == nil && id == "" {
			select {
			case err = <-done:
			case <-ctx.Done():
				return false
			}
		}
		if err == nil {
			return true
		}
		if _, gone := c.threads.ChatOf(w.waiter); gone != nil {
			log.Printf("orchestrator: thread %s did not get the result of its child %s: %v", w.waiter, w.thread, err)
			return false
		}
		if errors.Is(err, threads.ErrToldDeleted) { // the parent is there, so the child was deleted
			log.Printf("orchestrator: thread %s did not get the result of its child %s, which was deleted", w.waiter, w.thread)
			return false
		}
		log.Printf("orchestrator: thread %s did not get the result of its child %s, trying again in %v: %v", w.waiter, w.thread, pause, err)
		select {
		case <-ctx.Done():
			return false
		case <-time.After(pause):
		}
		pause = min(2*pause, retryMost)
		if ch, gone := c.threads.ChatOf(w.thread); gone != nil || ch.Deleting {
			log.Printf("orchestrator: thread %s did not get the result of its child %s, which was deleted", w.waiter, w.thread)
			return false
		}
	}
}

// outcomeText is how a child's turn ended, as its result tells the parent; asleep says the owner put the child to
// sleep before it ended.
func outcomeText(t turn, asleep bool) string {
	switch {
	case asleep && t.byOwner:
		return "was put to sleep by the owner"
	case asleep && !t.unread:
		return "was put to sleep"
	case t.outcome == outcomeStopped:
		return "was stopped by the owner"
	case t.outcome == outcomeFailed && t.reason != "":
		return "failed: " + t.reason
	case t.outcome == outcomeFailed:
		return "failed"
	}
	return "completed"
}
