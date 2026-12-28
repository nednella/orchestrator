package limits

import (
	"context"
	"errors"
)

// Service is the plan limits for the front end, which hears of each change as the limits event.
type Service struct {
	t   *Trackers
	ctx func() context.Context
}

func NewService(t *Trackers, ctx func() context.Context) *Service { return &Service{t: t, ctx: ctx} }

// Limits are the plan limits of each agent a thread can run on, as last read.
func (s *Service) Limits() []Limits { return s.t.Limits() }

// RefreshLimits reads the plan limits of each agent now, as the owner asked: from a live thread that tells them, else from
// the agent itself when the values are over 5 minutes old. A read that fails is the answer's error, not the call's.
func (s *Service) RefreshLimits() ([]Limits, error) {
	all, err := s.t.Refresh(s.ctx())
	if err != nil {
		return all, errors.New("The app is stopping")
	}
	return all, nil
}
