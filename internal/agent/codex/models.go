package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/rpc"
	"github.com/nednella/orchestrator/internal/environ"
)

// listLimit is how long codex may take to list its models. Its first run on a Mac waits until macOS has checked it.
const listLimit = 90 * time.Second

// persistent is a level at which a turn may go on for days.
const persistent = "persistent"

func (p Provider) Models(ctx context.Context) ([]agent.Model, error) { return p.catalog.Models(ctx) }

func (p Provider) ValidModel(model, effort string) error {
	return agent.CheckModel(label, p.catalog.Known(), model, effort)
}

func (p Provider) listModels() (models []agent.Model, err error) {
	err = p.ask(context.Background(), listLimit, func(call caller, done func(error)) {
		listModels(call, func(listed []agent.Model, err error) {
			models = listed
			done(err)
		})
	})
	return models, err
}

// ask has a codex of its own, with no thread and so at no cost, do what do asks of it until that calls done.
func (p Provider) ask(ctx context.Context, limit time.Duration, do func(call caller, done func(error))) error {
	path, err := environ.LookPath(p.environ, name)
	if err != nil {
		return errNotInstalled
	}
	argv := p.Command(agent.Launch{})
	argv[0] = path
	return askAlone(ctx, limit, argv, p.environ, func(call caller, done func(error)) {
		askAccount(call, func(err error) {
			if err != nil {
				done(err)
				return
			}
			do(call, done)
		})
	})
}

// askAlone has the codex that argv starts in env, which opens no thread, do what do asks of it until that calls done.
func askAlone(ctx context.Context, limit time.Duration, argv, env []string, do func(call caller, done func(error))) error {
	ctx, stop := context.WithTimeout(ctx, limit)
	defer stop()
	process, err := agent.StartProcess(ctx, agent.Start{Argv: argv, Env: env, Echo: io.Discard, StopGrace: time.Second})
	if err != nil {
		return err
	}
	answered := false
	var failure error
	done := func(err error) {
		answered, failure = true, err
		stop()
	}
	codex := rpc.New(name, process.Stdin, func(rpc.Request) {}, func(string, ...any) {})
	// Last, since it answers what still waits with codex's exit, which says less than the errors below.
	defer codex.End()
	greet(codex, codex.Call, func(err error) {
		if err != nil {
			done(err)
			return
		}
		do(codex.Call, done)
	})
	codex.Run(process.Stdout)
	late := ctx.Err()
	_ = process.Wait()
	switch {
	case answered:
		return failure
	case late != nil:
		return errors.New("Codex did not answer in time")
	}
	said, _, _ := strings.Cut(strings.TrimSpace(process.Stderr()), "\n")
	return errors.New(strings.TrimSuffix("Codex ended before it answered: "+said, ": "))
}

// listModels asks codex for the models of the owner's account, page by page.
func listModels(call caller, done func([]agent.Model, error)) {
	var models []agent.Model
	var next func(cursor *string)
	next = func(cursor *string) {
		call("model/list", map[string]any{"cursor": cursor}, func(r json.RawMessage, err error) {
			var page struct {
				Models []listed `json:"data"`
				Next   *string  `json:"nextCursor"`
			}
			if err == nil {
				err = json.Unmarshal(r, &page)
			}
			if err != nil {
				done(nil, fmt.Errorf("codex model/list: %w", err))
				return
			}
			for _, m := range page.Models {
				switch {
				case m.Hidden:
				case m.Default:
					models = slices.Insert(models, 0, m.model())
				default:
					models = append(models, m.model())
				}
			}
			switch {
			case page.Next != nil && len(page.Models) > 0:
				next(page.Next)
			case len(models) == 0:
				done(nil, errors.New("codex model/list gives none"))
			default:
				done(models, nil)
			}
		})
	}
	next(nil)
}

// listed is a model as codex lists it.
type listed struct {
	ID      string `json:"model"`
	Name    string `json:"displayName"`
	Hidden  bool   `json:"hidden"`
	Default bool   `json:"isDefault"`
	Efforts []struct {
		ID string `json:"reasoningEffort"`
	} `json:"supportedReasoningEfforts"`
	Effort string `json:"defaultReasoningEffort"`
}

func (l listed) model() agent.Model {
	m := agent.Model{ID: modelPrefix + l.ID, Name: l.Name, Short: l.Name, Full: modelPrefix + l.ID}
	for _, e := range l.Efforts {
		if e.ID == "" || e.ID == persistent {
			continue
		}
		m.Efforts = append(m.Efforts, agent.Effort{ID: e.ID, Label: effortLabel(e.ID)})
		if e.ID == l.Effort {
			m.Default = e.ID
		}
	}
	return m
}

func effortLabel(id string) string {
	if id == "xhigh" {
		return "Extra High"
	}
	return strings.ToUpper(id[:1]) + id[1:]
}

// defaultEffort is the level of the model that codex picks, "" when models do not say.
func defaultEffort(models []agent.Model, model string) string {
	i := slices.IndexFunc(models, func(m agent.Model) bool { return m.ID == model })
	if i < 0 {
		return ""
	}
	return models[i].Default
}
