package github

import "context"

// Service is the connection to GitHub for the front end, which hears of each change as the github event.
type Service struct {
	g   *Gateway
	ctx func() context.Context
}

func NewService(g *Gateway, ctx func() context.Context) *Service { return &Service{g: g, ctx: ctx} }

// GitHubStatus says whether the app is connected to GitHub, and why not.
func (s *Service) GitHubStatus() Status { return s.g.conn.now() }

// ConnectGitHub asks for the token again, as the owner asked, and says how it went. It lasts as long as the 1Password
// prompt.
func (s *Service) ConnectGitHub() Status { return s.g.Connect(s.ctx()) }
