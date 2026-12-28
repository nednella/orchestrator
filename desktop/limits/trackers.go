package limits

import (
	"context"
	"errors"
	"path/filepath"
	"sync"

	"github.com/nednella/orchestrator/internal/agents"
	"github.com/nednella/orchestrator/internal/chat"
)

// Trackers are the plan limits of every agent, a Tracker for each.
type Trackers struct {
	agents agents.Registry
	byName map[string]*Tracker
}

// New tracks the limits of each agent of registry. An agent asked for its limits outside a thread gets a folder of its
// own in stateDir.
func New(registry agents.Registry, threads Threads, ask Asker, stateDir string, emit func(string, any)) *Trackers {
	t := &Trackers{agents: registry, byName: map[string]*Tracker{}}
	for _, p := range registry.Providers {
		t.byName[p.Name()] = newTracker(p, threads, ask, filepath.Join(stateDir, "usage-probe-"+p.Name()), emit)
	}
	return t
}

// Run keeps the limits of each agent whose threads run fresh, until ctx ends.
func (t *Trackers) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, tracker := range t.byName {
		wg.Go(func() { tracker.Run(ctx) })
	}
	wg.Wait()
}

// Seen takes a rate_limit event that a turn of the agent provider streamed.
func (t *Trackers) Seen(provider string, e chat.Event) {
	if p, err := t.agents.Named(provider); err == nil {
		t.byName[p.Name()].Seen(e)
	}
}

// Limits are the limits of each agent a thread can run on, as last read.
func (t *Trackers) Limits() []Limits {
	all := []Limits{}
	for _, tracker := range t.installed() {
		all = append(all, tracker.Limits())
	}
	return all
}

// Refresh asks each agent a thread can run on at once, as the owner asked, so a slow one holds up no other.
func (t *Trackers) Refresh(ctx context.Context) ([]Limits, error) {
	trackers := t.installed()
	errs := make([]error, len(trackers))
	var wg sync.WaitGroup
	for i, tracker := range trackers {
		wg.Go(func() { _, errs[i] = tracker.Refresh(ctx) })
	}
	wg.Wait()
	return t.Limits(), errors.Join(errs...)
}

func (t *Trackers) installed() []*Tracker {
	var trackers []*Tracker
	for _, p := range t.agents.Installed() {
		trackers = append(trackers, t.byName[p.Name()])
	}
	return trackers
}
