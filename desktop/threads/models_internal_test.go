package threads

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/claude"
	"github.com/nednella/orchestrator/internal/agents"
)

type slowAgent struct{ claude.Provider }

func (slowAgent) Name() string { return "slow" }

func (slowAgent) Models(ctx context.Context) ([]agent.Model, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

type plainAgent struct{ claude.Provider }

func (plainAgent) Name() string { return "plain" }

func (plainAgent) Models(context.Context) ([]agent.Model, error) {
	return []agent.Model{{ID: "plain/one"}}, nil
}

func TestASlowAgentIsNotWaitedForLong(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &Threads{agents: agents.Registry{Providers: []agent.Provider{slowAgent{}}}}
		asked := time.Now()
		if models, err := s.Models(t.Context(), "slow"); err == nil || time.Since(asked) != modelsWait {
			t.Errorf("Models = %v, %v after %v, want an error after %v", models, err, time.Since(asked), modelsWait)
		}
	})
}

// The front end takes an empty list, never null.
func TestAModelWithNoEffortsHasAnEmptyList(t *testing.T) {
	s := &Threads{agents: agents.Registry{Providers: []agent.Provider{plainAgent{}}}}
	models, err := s.Models(t.Context(), "plain")
	if err != nil || len(models) != 1 || models[0].Efforts == nil {
		t.Errorf("Models = %#v, %v, want one model with an empty list of efforts", models, err)
	}
}
