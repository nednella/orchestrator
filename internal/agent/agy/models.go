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
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/environ"
)

// listLimit is how long agy may take to list its models: its command asks Google for them.
const listLimit = 30 * time.Second

func (p Provider) Models(ctx context.Context) ([]agent.Model, error) { return p.catalog.Models(ctx) }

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
	return agent.CheckModel(label, p.catalog.Known(), model, effort)
}
