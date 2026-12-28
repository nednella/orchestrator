package agy

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/environ"
)

const (
	// listLimit is how long agy may take to list its models: its command asks Google for them.
	listLimit = 30 * time.Second
	// listFresh is how old a list may get before the next look at it asks agy again.
	listFresh = 10 * time.Minute
)

// catalog keeps the models of the owner's account as agy listed them last.
type catalog struct {
	mu     sync.Mutex
	models []agent.Model
	err    error // of the last listing
	at     time.Time
	// listing is closed when the listing that runs ends, nil while none runs.
	listing chan struct{}
}

func (c *catalog) known() []agent.Model {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.models
}

// Models gives the last list at once, and has agy list them again when it is old. The first time it waits for agy, which
// goes on listing for the next call when ctx ends.
func (p Provider) Models(ctx context.Context) ([]agent.Model, error) {
	c := p.catalog
	c.mu.Lock()
	if c.listing == nil && time.Since(c.at) > listFresh {
		c.listing = make(chan struct{})
		go p.list(c.listing)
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

// list asks agy for its models and keeps them; a failed listing leaves the ones it has.
func (p Provider) list(done chan struct{}) {
	models, err := p.listModels()
	c := p.catalog
	c.mu.Lock()
	defer c.mu.Unlock()
	c.err = err
	if err == nil {
		c.models, c.at = models, time.Now()
	}
	c.listing = nil
	close(done)
}

func (p Provider) listModels() ([]agent.Model, error) {
	out, err := p.run(context.Background(), listLimit, "models")
	if err != nil {
		return nil, err
	}
	models := readModels(string(out))
	if len(models) == 0 {
		return nil, errors.New("agy models lists none")
	}
	return models, nil
}

// run has agy's command answer args, for at most limit.
func (p Provider) run(ctx context.Context, limit time.Duration, args ...string) ([]byte, error) {
	path, err := environ.LookPath(p.environ, name)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env, cmd.WaitDelay = p.environ, time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		// Its first line says only that it fetches what it was asked for.
		said := strings.TrimSpace(stderr.String())
		return nil, fmt.Errorf("agy %s: %w: %s", args[0], cmp.Or(ctx.Err(), err), said[strings.LastIndex(said, "\n")+1:])
	}
	return out, nil
}

// efforts are the levels a model of agy's may have, weakest first.
var efforts = []agent.Effort{{ID: "low", Label: "Low"}, {ID: "medium", Label: "Medium"}, {ID: "high", Label: "High"}, {ID: "xhigh", Label: "Extra High"}, {ID: "max", Label: "Max"}}

// readModels makes one model of the rows of a family, which has a row for each of its levels, as
// "gemini-4-neon-high<tab>Gemini Neon (High)".
func readModels(out string) []agent.Model {
	var models []agent.Model
	for line := range strings.Lines(out) {
		id, name, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if !ok {
			continue
		}
		var levels []agent.Effort
		for _, e := range efforts {
			family, leveled := strings.CutSuffix(id, "-"+e.ID)
			if at := len(name) - len(e.ID) - len(" ()"); leveled && at > 0 && strings.EqualFold(name[at:], " ("+e.ID+")") {
				id, name, levels = family, name[:at], []agent.Effort{e}
				break
			}
		}
		id = modelPrefix + id
		i := slices.IndexFunc(models, func(m agent.Model) bool { return m.ID == id })
		if i < 0 {
			i = len(models)
			models = append(models, agent.Model{ID: id, Name: name, Short: name, Full: id})
		}
		models[i].Efforts = append(models[i].Efforts, levels...)
	}
	for _, m := range models {
		slices.SortFunc(m.Efforts, func(a, b agent.Effort) int {
			return cmp.Compare(slices.Index(efforts, a), slices.Index(efforts, b))
		})
	}
	return models
}

func (p Provider) ValidModel(model, effort string) error {
	return agent.CheckModel(label, p.catalog.known(), model, effort)
}
