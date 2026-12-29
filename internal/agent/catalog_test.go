package agent

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

func TestAnOldListIsGivenWhileTheAgentListsAgain(t *testing.T) {
	t.Parallel()
	var runs atomic.Int32
	c := NewCatalog(func() ([]Model, error) {
		runs.Add(1)
		return nil, errors.New("broken")
	})
	old := []Model{{ID: "agy/old"}}
	c.models, c.at = old, time.Now().Add(-listFresh-time.Second)
	for range 2 {
		if models, err := c.Models(t.Context()); err != nil || !reflect.DeepEqual(models, old) {
			t.Fatalf("Models = %v, %v, want the last good list", models, err)
		}
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
			c.mu.Lock()
			ended := c.listing == nil
			c.mu.Unlock()
			if ended {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the agent still lists")
			}
		}
	}
	if runs.Load() != 2 {
		t.Errorf("the agent was asked %d times, want again after it failed", runs.Load())
	}
}

func TestASlowListIsNotWaitedForPastTheContext(t *testing.T) {
	t.Parallel()
	var runs atomic.Int32
	answer := make(chan struct{})
	c := NewCatalog(func() ([]Model, error) {
		runs.Add(1)
		<-answer
		return []Model{{ID: "agy/new"}}, nil
	})
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := c.Models(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Models = %v", err)
	}
	close(answer)
	if models, err := c.Models(t.Context()); err != nil || len(models) != 1 || runs.Load() != 1 {
		t.Errorf("Models = %v, %v after %d runs, want the list the first call began", models, err, runs.Load())
	}
}
