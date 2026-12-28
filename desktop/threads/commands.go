package threads

import (
	"context"
	"errors"
	"fmt"
	"strings"

	ctl "github.com/nednella/orchestrator/internal/control"
	"github.com/nednella/orchestrator/internal/project"
	"github.com/nednella/orchestrator/internal/prompts"
	"github.com/nednella/orchestrator/internal/thread"
)

// Commands answers the tools that work on threads.
type Commands struct{ s *Threads }

func NewCommands(s *Threads) *Commands { return &Commands{s: s} }

func started(s Thread) string { return fmt.Sprintf("started thread %d: %s", s.N, s.Title) }

// New starts a thread with the access option, Supervised unless set, titled with the words given, and gives it the
// prompt, sent unless the project says manual. A prompt from a thread is framed as that thread's handover, so the new
// one does not take it for the owner's. With the orchestrator option it starts an orchestrator, whose grant is the access
// option. The model and effort options pick those of the new thread. A thread that is not Full access cannot start one that
// is, or that has a Full grant.
func (c *Commands) New(ctx context.Context, req ctl.Request) (string, error) {
	access, err := thread.ParseAccess(req.Opts["access"])
	if err != nil {
		return "", err
	}
	if _, err := thread.ParseName(req.Thread); err != nil {
		return "", errors.New("no calling thread")
	}
	if err := c.s.mayGive(req.Thread, access); err != nil {
		return "", err
	}
	model := project.Model{Model: req.Opts["model"], Effort: req.Opts["effort"]}
	if err := c.s.checkNamed(ctx, model); err != nil {
		return "", err
	}
	prompt := req.Opts["prompt"]
	if prompt != "" {
		prompt = FromApp(prompts.Handover(prompt))
	}
	proj, ok := c.s.ProjectByKey(req.Project)
	if !ok {
		return "", fmt.Errorf("no project %q", req.Project)
	}
	title := strings.Join(req.Args, " ")
	var s Thread
	if req.Opts["orchestrator"] != "" {
		s, err = c.s.createOrchestratorIn(proj, title, prompt, StartOptions{Model: model, Grant: access})
	} else {
		s, err = c.s.createIn(proj, title, prompt, 0, "", "", "", forkStart{}, StartOptions{Model: model, Access: access, Place: placeFor(c.s.placeSetting(), 0, "")})
	}
	if err != nil {
		return "", err
	}
	return started(s), nil
}

// Track tells the app which branch the asking thread works on.
func (c *Commands) Track(_ context.Context, req ctl.Request) (string, error) {
	branch := strings.TrimSpace(req.Opts["branch"])
	if branch == "" {
		return "", errors.New("track needs a branch")
	}
	if _, err := thread.ParseName(req.Thread); err != nil {
		return "", errors.New("no calling thread")
	}
	if err := c.s.Track(req.Thread, branch); err != nil {
		return "", err
	}
	return "tracking " + branch, nil
}

// Branch renames the branch the asking thread's start made for it.
func (c *Commands) Branch(_ context.Context, req ctl.Request) (string, error) {
	name := strings.TrimSpace(req.Opts["name"])
	if name == "" {
		return "", errors.New("branch needs a name")
	}
	if _, err := thread.ParseName(req.Thread); err != nil {
		return "", errors.New("no calling thread")
	}
	old := c.s.branchOf(req.Thread)
	if err := c.s.RenameBranch(req.Thread, name); err != nil {
		return "", err
	}
	return "renamed " + old + " to " + name, nil
}
