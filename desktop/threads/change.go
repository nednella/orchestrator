package threads

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/bus"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/host"
	"github.com/nednella/orchestrator/internal/term"
	"github.com/nednella/orchestrator/internal/thread"
)

var (
	errModelDuringTurn     = errors.New("Change the model when the turn ends")
	errModelWhileSubagents = errors.New("Change the model when the subagents end")
	errModelChanging       = errors.New("Wait until the change of the model ends")
	errSideKeepsAgent      = errors.New("A side chat keeps its agent")
	errPutToSleep          = errors.New("it was put to sleep")
)

// SetModel gives the thread id the model between turns. A model of another agent changes the thread's agent: the new one
// begins a conversation of its own, whose first message the host puts the chat so far before, at its own level. The
// thread starts again under its id, also one that sleeps, so a change that cannot work fails here: it then goes back to
// the agent, the model and the conversation it had. With another model of the same agent a live thread starts again with
// its conversation resumed, and a settled one starts with it at its next wake.
func (s *Threads) SetModel(id, model string) error {
	name, err := thread.ParseName(id)
	if err != nil {
		return err
	}
	if err := s.startingError(id); err != nil {
		return err
	}
	if name.IsShell() {
		return errNotThread
	}
	if model == "" {
		return errors.New("Pick a model")
	}
	to, err := s.agents.Of(model)
	if err != nil {
		return err
	}
	if err := s.agents.CheckInstalled(to); err != nil {
		return err
	}
	if err := to.ValidModel(model, ""); err != nil {
		return err
	}
	s.mu.Lock()
	changing := s.changing[id] != nil
	s.mu.Unlock()
	if changing {
		return errModelChanging
	}
	if err := s.SessionOpens(id); err != nil {
		return err
	}
	defer s.startWake(name)()
	s.mu.Lock()
	in, known := s.infoOf(id)
	s.mu.Unlock()
	from, err := s.agents.Named(in.Provider)
	switch {
	case !known:
		return fmt.Errorf("No thread %s", id)
	case err != nil:
		return err
	case from.Name() == to.Name() && in.Model == model:
		return nil
	case from.Name() != to.Name() && in.Side:
		return errSideKeepsAgent
	}
	end := s.startChange(id)
	live, err := s.stopToChange(name)
	if err == nil {
		err = s.changeRun(name, from, to, model, live)
	}
	end(err)
	return err
}

// startChange marks the thread's agent or model as being changed and gives the func that ends the mark. Until then the
// thread takes no other change, what it is told is held, and AwaitChange waits. The func takes the error of the change:
// a thread put to sleep meanwhile loses the commands held for it, also one held just after the sleep dropped the rest.
func (s *Threads) startChange(id string) func(error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changing := make(chan struct{})
	s.changing[id], s.restarting[id] = changing, true
	return func(err error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if errors.Is(err, errPutToSleep) {
			s.dropCommands(id)
		}
		delete(s.changing, id)
		delete(s.restarting, id)
		close(changing)
		s.sync()
	}
}

// AwaitChange waits until no change of the thread's agent or model runs, or ctx ends.
func (s *Threads) AwaitChange(ctx context.Context, id string) {
	s.mu.Lock()
	changing := s.changing[id]
	s.mu.Unlock()
	if changing == nil {
		return
	}
	select {
	case <-changing:
	case <-ctx.Done():
	}
}

// stopToChange stops the thread for a change of its agent or model, unless its host is busy, and says whether it ran. It
// holds createMu, as checkAccess does.
func (s *Threads) stopToChange(name thread.Name) (live bool, err error) {
	id := name.String()
	s.createMu.Lock()
	defer s.createMu.Unlock()
	s.mu.Lock()
	_, live = s.liveInfo(id)
	_, settled := s.ended[id]
	deleted, deleting, n := s.deleted[id], s.deleting[id], s.nums[id]
	subagents := s.background[id].Subagents > 0
	s.mu.Unlock()
	switch {
	case deleted:
		return false, fmt.Errorf("Thread %s was deleted", id)
	case deleting:
		return false, fmt.Errorf("Thread %d is being deleted", n)
	case s.life.CleaningUp(id):
		return false, fmt.Errorf("Thread %d is being cleaned up; change its model when that ends", n)
	case settled:
		return false, nil
	case !live:
		return false, fmt.Errorf("No thread %s", id)
	}
	idle, err := s.holdIdle(name)
	switch {
	case err != nil:
		return false, flagsFailed(name, "model", err)
	case !idle && subagents:
		return false, errModelWhileSubagents
	case !idle:
		return false, errModelDuringTurn
	}
	err = s.settle(id, chat.StopRestart, "")
	if errors.As(err, new(errAsleep)) {
		return false, nil // another settle came first, as the one after a child's result
	}
	if err != nil {
		s.release(name)
		return false, err
	}
	return true, nil
}

// holdIdle holds the live thread's host when it is idle, so it takes no message until it stops, and says whether it was.
func (s *Threads) holdIdle(name thread.Name) (bool, error) {
	socket, err := s.readyHost(name)
	if err != nil {
		return false, err
	}
	return host.Hold(s.context(), socket)
}

// changeRun gives the settled thread the model of the agent to, and starts it when it ran or its agent changed. It holds
// no lock that another thread needs while the agent starts.
func (s *Threads) changeRun(name thread.Name, from, to agent.Provider, model string, live bool) error {
	id := name.String()
	s.awaitHostExit(name)
	// It takes in the conversation the log names last, so the usage read below is of the right transcript.
	s.conversationOf(id)
	s.mu.Lock()
	rec := s.recordOf(id)
	s.mu.Unlock()
	// Before the new agent is stored, since a count reads the way of the agent the thread has.
	s.countUsage(id, rec, true)
	run := thread.Run{Provider: to.Name(), Model: model}
	if from.Name() == to.Name() {
		run, _ = s.latestRun(id)
		run.Model, run.Fast, run.AgentModel, run.AgentEffort = model, run.Fast && s.hasFast(to, model), "", ""
	}
	if from.Name() == to.Name() && !live {
		return s.setRun(name, run, false)
	}
	if from.Name() != to.Name() {
		s.stopServers(false, id)
	}
	if err := s.setRun(name, run, true); err != nil {
		if live {
			s.wakeAgain(name)
		}
		return err
	}
	before, err := s.startMarked(name, "")
	if err == nil {
		err = s.opens(name, to, before)
	}
	return s.endChange(name, to, live, err)
}

// hasFast says whether the agent p has its faster mode for the model. It takes mu.
func (s *Threads) hasFast(p agent.Provider, model string) bool {
	models, err := s.Models(s.context(), p.Name())
	return err == nil && slices.ContainsFunc(models, func(m agent.Model) bool { return m.Fast && (m.ID == model || m.Full == model) })
}

// runOf is what the thread's agent runs as.
func runOf(in term.Info, rec thread.Record) thread.Run {
	return thread.Run{Provider: in.Provider, Model: in.Model, Effort: in.Effort, Fast: in.Fast, Conversation: rec.Conversation, Transcript: rec.Transcript, AgentModel: rec.AgentModel, AgentEffort: rec.AgentEffort}
}

// latestRun is what the thread's agent runs as, and what it ran as before a change that has not ended, nil for none. It
// takes mu.
func (s *Threads) latestRun(id string) (run thread.Run, before *thread.Run) {
	s.mu.Lock()
	defer s.mu.Unlock()
	in, _ := s.infoOf(id)
	rec := s.recordOf(id)
	return runOf(in, rec), rec.Before
}

// setRun saves run as what the settled thread's agent runs as from its next start. With undo the record keeps the run
// it had, until endChange. What the chat log holds until now is an earlier run's. It takes mu.
func (s *Threads) setRun(name thread.Name, run thread.Run, undo bool) error {
	id := name.String()
	s.mu.Lock()
	r := s.readers[id]
	s.mu.Unlock()
	if r != nil {
		r.forgetCurrent()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.ended[id]
	if !ok {
		return fmt.Errorf("Thread %s did not go to sleep", id)
	}
	in, rec := e.info, e.rec
	e.rec.Before = nil
	if undo {
		had := runOf(in, rec)
		e.rec.Before = &had
	}
	e.info.Provider, e.info.Model, e.info.Effort, e.info.Fast = run.Provider, run.Model, run.Effort, run.Fast
	e.rec.Conversation, e.rec.Transcript, e.rec.AgentModel, e.rec.AgentEffort = run.Conversation, run.Transcript, run.AgentModel, run.AgentEffort
	events, err := chat.ReadLog(s.chatLogPath(name), rec.Observed)
	if err == nil && len(events) > 0 {
		e.rec.Observed = events[len(events)-1].Seq
	}
	if err == nil {
		err = bus.WriteState(s.stateDir, e.record())
	}
	if err != nil {
		e.info, e.rec = in, rec
		return fmt.Errorf("saving the thread's model: %w", err)
	}
	s.sync()
	return nil
}

// opens waits until the agent p, which the thread just started, can take a message. before is the last event of the
// thread's runs before this one.
func (s *Threads) opens(name thread.Name, p agent.Provider, before int64) error {
	var err error
	if p.Capabilities().SessionFirst {
		err = s.awaitSession(s.context(), p.Label(), name, before)
	} else {
		err = s.awaitHost(name, before)
	}
	if last := s.lastRunEvent(name, before); err != nil && last.Kind == chat.KindExit && last.Stop == chat.StopSettle {
		return errPutToSleep
	}
	return err
}

// endChange ends a change of the thread's agent or model whose run started with err. A run that started stays. After one
// that did not, the thread has the run it had before, and starts again when wake is set and nobody put it to sleep. A
// quit of the app leaves the change for the next start of the app to end.
func (s *Threads) endChange(name thread.Name, to agent.Provider, wake bool, err error) error {
	if err == nil {
		s.keepRun(name.String())
		return nil
	}
	ctx := s.context()
	if ctx.Err() != nil {
		return err
	}
	s.stopRun(ctx, name)
	s.Refresh()
	had, before := s.latestRun(name.String())
	if before != nil {
		had = *before
	}
	if undo := s.setRun(name, had, false); undo != nil {
		log.Printf("orchestrator: putting back the agent of thread %s: %v", name, undo)
		return err
	}
	if wake && !errors.Is(err, errPutToSleep) {
		s.wakeAgain(name)
	}
	if had.Provider == to.Name() {
		return fmt.Errorf("%s did not start with the new model, so this thread keeps the one it had: %w", to.Label(), err)
	}
	return fmt.Errorf("%s did not start, so this thread stays on %s: %w", to.Label(), s.agentOf(had.Provider).Label, err)
}

// wakeAgain wakes the thread whose change of agent or model failed.
func (s *Threads) wakeAgain(name thread.Name) {
	before, err := s.startMarked(name, "")
	if err == nil {
		err = s.awaitHost(name, before)
	}
	if err != nil {
		log.Printf("orchestrator: waking thread %s after its model did not change: %v", name, err)
	}
}

// keepRun drops the run the thread had before its change of agent or model, which cannot fail any more. It takes mu.
func (s *Threads) keepRun(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rec, ok := s.records[id]; ok {
		rec.Before = nil
		s.records[id] = rec
	}
	if e, ok := s.ended[id]; ok {
		e.rec.Before = nil
	}
	rec, err := bus.ReadState(s.stateDir, id)
	if err == nil && rec.Before != nil {
		rec.Before = nil
		err = bus.WriteState(s.stateDir, rec)
	}
	if err != nil {
		log.Printf("orchestrator: saving the state of thread %s: %v", id, err)
	}
}

// endChanges ends each change of a thread's agent or model that a quit or a crash of the app cut off: the new run stays
// when it opens, or when it has a conversation, and else the thread goes back to the run it had.
func (s *Threads) endChanges() {
	s.mu.Lock()
	ids := map[string]bool{} // by thread, whether it runs
	for id, rec := range s.records {
		if _, live := s.liveInfo(id); live && rec.Before != nil {
			ids[id] = true
		}
	}
	for id, e := range s.ended {
		if e.rec.Before != nil {
			ids[id] = false
		}
	}
	s.mu.Unlock()
	for id, live := range ids {
		end := s.startChange(id)
		go func() {
			var err error
			defer func() { end(err) }()
			name, err := thread.ParseName(id)
			if err != nil {
				return
			}
			defer s.startWake(name)()
			s.mu.Lock()
			in, _ := s.infoOf(id)
			s.mu.Unlock()
			p, err := s.agents.Named(in.Provider)
			if err != nil {
				log.Printf("orchestrator: ending the change of thread %s: %v", id, err)
				return
			}
			if live {
				err = s.opens(name, p, s.lastStart(name))
			} else if s.conversationOf(id) == "" {
				err = errors.New("the app quit while it started")
			}
			if err = s.endChange(name, p, live, err); err != nil {
				log.Printf("orchestrator: thread %s: %v", id, err)
			}
		}()
	}
}

// lastStart is the seq of the start of the thread's latest run, 0 for none.
func (s *Threads) lastStart(name thread.Name) int64 {
	starts := s.starts(name)
	if len(starts) == 0 {
		return 0
	}
	return starts[len(starts)-1].Seq
}

// starts are the starts of runs in the thread's chat log.
func (s *Threads) starts(name thread.Name) []chat.Event {
	events, err := chat.ReadLog(s.chatLogPath(name), 0, chat.KindStart)
	if err != nil {
		log.Printf("orchestrator: reading the chat log of %s: %v", name, err)
	}
	return events
}

// changeFlags are the host's flags for a run of the agent provider with the model that the owner changed the thread to,
// and for one that begins a new conversation in a thread that changed its agent, which gets the chat before it.
func (s *Threads) changeFlags(name thread.Name, provider, model, conversation string) []string {
	s.mu.Lock()
	had := s.recordOf(name.String()).Before
	s.mu.Unlock()
	var flags []string
	if had != nil {
		flags = append(flags, "--model", model)
	}
	if conversation == "" && (had != nil && had.Provider != provider || chat.Began(s.starts(name), provider) > 0) {
		flags = append(flags, "--fresh")
	}
	return flags
}
