// Package agents lists the agents orchestrator runs.
package agents

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/environ"
)

// Headlesses are the agents the digest can run on, in the order it tries them.
var Headlesses = []agent.Headless{agent.ClaudeHeadless}

// Registry makes the provider each thread starts with. Dirs are the app's folders the agent may use. Env is the
// environment the agent is found and told its settings by; the process's when nil.
type Registry struct {
	Dirs []string
	Env  []string
}

// Provider is claude.
func (r Registry) Provider() agent.Provider {
	return agent.Claude{ConfigDir: claudeConfigDir(r.environ()), Dirs: r.Dirs}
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

// claudeConfigDir is where claude keeps the user's settings in the environment env, "" when there is no home.
func claudeConfigDir(env []string) string {
	if dir := environ.Get(env, "CLAUDE_CONFIG_DIR"); dir != "" {
		return dir
	}
	home := environ.Get(env, "HOME")
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".claude")
}
