// Package agents lists the agents orchestrator runs.
package agents

import (
	"fmt"
	"os"
	"strings"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/agy"
	"github.com/nednella/orchestrator/internal/agent/claude"
	"github.com/nednella/orchestrator/internal/environ"
)

// Headlesses are the agents the digest can run on, in the order it tries them.
var Headlesses = []agent.Headless{claude.Headless}

// Connector is the agent named name, for a thread's host. The host can run agy, which the Registry leaves out: it has no
// agent.Provider yet, so the app offers none of its models and starts no thread on it.
func Connector(name string) (agent.Connector, error) {
	if connector := (agy.Provider{}); name == connector.Name() {
		return connector, nil
	}
	return New(nil, nil).Named(name)
}

// ValidModel reports a model that no agent takes, or an effort its agent does not take.
func ValidModel(model, effort string) error { return New(nil, nil).ValidModel(model, effort) }

// Registry is the agents a thread can run on, the default first. Env is the environment their commands are found in.
type Registry struct {
	Providers []agent.Provider
	Env       []string
}

// New is every agent orchestrator runs. dirs are the app's folders the agents may use. env is the environment they are
// found and told their settings by; the process's when nil.
func New(dirs, env []string) Registry {
	if env == nil {
		env = os.Environ()
	}
	return Registry{Providers: []agent.Provider{claude.Provider{ConfigDir: claude.ConfigDir(env), Dirs: dirs}}, Env: env}
}

// Default is the agent that runs a thread for which nothing picks one.
func (r Registry) Default() agent.Provider { return r.Providers[0] }

// Named is the agent named name. No name is the default: what was written before orchestrator ran a second agent names
// none.
func (r Registry) Named(name string) (agent.Provider, error) {
	if name == "" {
		return r.Default(), nil
	}
	for _, p := range r.Providers {
		if p.Name() == name {
			return p, nil
		}
	}
	return nil, fmt.Errorf("no agent %q", name)
}

// Of is the agent that takes model: the one named before its "/", and the default for an id with none.
func (r Registry) Of(model string) (agent.Provider, error) {
	name, _, prefixed := strings.Cut(model, "/")
	if !prefixed {
		return r.Default(), nil
	}
	p, err := r.Named(name)
	if err != nil {
		return nil, fmt.Errorf("model %q is for the agent %q, which orchestrator does not run", model, name)
	}
	return p, nil
}

// ValidModel reports a model that no agent takes, or an effort its agent does not take. An empty value passes.
func (r Registry) ValidModel(model, effort string) error {
	p, err := r.Of(model)
	if err != nil {
		return err
	}
	return p.ValidModel(model, effort)
}

// Programs are the commands the agents run by.
func (r Registry) Programs() []string {
	programs := make([]string, len(r.Providers))
	for i, p := range r.Providers {
		programs[i] = program(p)
	}
	return programs
}

// CheckInstalled reports an agent whose command is not on the registry's PATH, naming the command.
func (r Registry) CheckInstalled(p agent.Provider) error {
	if _, err := environ.LookPath(r.Env, program(p)); err != nil {
		return fmt.Errorf("%s is not installed: it is not on PATH", program(p))
	}
	return nil
}

func program(p agent.Provider) string { return p.Command(agent.Launch{})[0] }
