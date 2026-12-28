// Package agents lists the agents orchestrator runs.
package agents

import (
	"fmt"
	"os"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/claude"
	"github.com/nednella/orchestrator/internal/environ"
)

// Headlesses are the agents the digest can run on, in the order it tries them.
var Headlesses = []agent.Headless{claude.Headless}

// Connector is the agent named name. No name is claude: an app that gives its host none runs only claude.
func Connector(name string) (agent.Connector, error) {
	switch name {
	case "", claude.Provider{}.Name():
		return claude.Provider{}, nil
	}
	return nil, fmt.Errorf("no agent %q", name)
}

// Registry makes the provider each thread starts with. Dirs are the app's folders the agent may use. Env is the
// environment the agent is found and told its settings by; the process's when nil.
type Registry struct {
	Dirs []string
	Env  []string
}

// Provider is claude.
func (r Registry) Provider() agent.Provider {
	return claude.Provider{ConfigDir: claude.ConfigDir(r.environ()), Dirs: r.Dirs}
}

// CheckInstalled reports a provider whose command is not on the registry's PATH, naming the command.
func (r Registry) CheckInstalled(p agent.Provider) error {
	program := p.Command(agent.Launch{})[0]
	if _, err := environ.LookPath(r.environ(), program); err != nil {
		return fmt.Errorf("%s is not installed: it is not on PATH", program)
	}
	return nil
}

func (r Registry) environ() []string {
	if r.Env != nil {
		return r.Env
	}
	return os.Environ()
}
