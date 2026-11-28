package issues

import (
	"context"

	"github.com/nednella/orchestrator/desktop/internal/media"
	"github.com/nednella/orchestrator/desktop/threads"
	"github.com/nednella/orchestrator/internal/project"
)

// Service is bound to the front end.
type Service struct {
	issues *Issues
	ctx    func() context.Context
}

// NewService binds the issues; ctx gives the app's context at call time.
func NewService(i *Issues, ctx func() context.Context) *Service { return &Service{issues: i, ctx: ctx} }

// Issues is the current project's open issues, cached unless refresh.
func (s *Service) Issues(refresh bool) ([]Issue, error) {
	list, err := s.issues.List(s.ctx(), s.issues.threads.Current(), refresh)
	if err != nil {
		return nil, err
	}
	return s.issues.WithThreads(list), nil
}

// StartIssue opens a thread for the issue and gives it the command of the action with that name, the section's
// default for "", followed by the prompt. A model or effort that is not empty wins over the action's and the labels',
// and fast runs the agent in its faster mode.
// An issue that has a live thread gets it back, and neither the prompt nor the images nor the model reaches it. images
// go with the command and the prompt as one message.
func (s *Service) StartIssue(number int, action, prompt, model, effort string, fast bool, images []media.Image) (threads.Thread, error) {
	v, _, err := s.issues.Start(s.ctx(), s.issues.threads.Current(), number, action, "", threads.StartOptions{Prompt: prompt, Images: images, Model: project.Model{Model: model, Effort: effort, Fast: fast}, Later: true})
	return v, err
}

// MoveIssue relabels the issue on GitHub so that it falls in the section, one of its moves; no thread starts.
// The queue is read again and arrives as the issues event.
func (s *Service) MoveIssue(number int, section string) error {
	return s.issues.Move(s.ctx(), number, section)
}

// UndoMove puts back the labels the last MoveIssue of the issue changed; the queue arrives as the issues event.
func (s *Service) UndoMove(number int) error {
	return s.issues.UndoMove(s.ctx(), number)
}

// IssueDetail is the issue's body and comments as GitHub renders them.
func (s *Service) IssueDetail(number int) (IssueDetail, error) {
	return s.issues.Detail(s.ctx(), s.issues.threads.Current().Dir, number)
}
