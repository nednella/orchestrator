package agent

import (
	"context"
	"sync"
	"time"
)

// listFresh is how old a list of models may get before the next look at it has the agent list them again.
const listFresh = 10 * time.Minute

// Catalog keeps the models of the owner's account as an agent listed them last, for an agent that takes seconds to do it.
type Catalog struct {
	list   func() ([]Model, error)
	mu     sync.Mutex
	models []Model
	err    error // of the last listing
	at     time.Time
	// listing is closed when the listing that runs ends, nil while none runs.
	listing chan struct{}
}

// NewCatalog is an empty catalog that list fills. An agent that lists no models is an error of list's.
func NewCatalog(list func() ([]Model, error)) *Catalog { return &Catalog{list: list} }

// Known is the last list, nil while there is none. It never waits on the agent.
func (c *Catalog) Known() []Model {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.models
}

// Models gives the last list at once, and has the agent list them again when it is old. The first time it waits for the
// agent, which goes on listing for the next call when ctx ends.
func (c *Catalog) Models(ctx context.Context) ([]Model, error) {
	c.mu.Lock()
	if c.listing == nil && time.Since(c.at) > listFresh {
		c.listing = make(chan struct{})
		go c.fill(c.listing)
	}
	models, listing := c.models, c.listing
	c.mu.Unlock()
	if models != nil {
		return models, nil
	}
	select {
	case <-listing:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.models == nil {
		return nil, c.err
	}
	return c.models, nil
}

// fill keeps the models the agent lists; a failed listing leaves the ones it has.
func (c *Catalog) fill(done chan struct{}) {
	models, err := c.list()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.err = err
	if err == nil {
		c.models, c.at = models, time.Now()
	}
	c.listing = nil
	close(done)
}
