package project

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Model is the model and effort level a thread's agent runs at. An empty field means unset, which leaves the choice to the agent.
// Fast runs the agent in its faster mode; only the owner picks it, so no config sets it.
type Model struct {
	Model  string `yaml:"model,omitempty"`
	Effort string `yaml:"effort,omitempty"`
	Fast   bool   `yaml:"-"`
}

func (m Model) over(base Model) Model {
	return Model{Model: cmp.Or(m.Model, base.Model), Effort: cmp.Or(m.Effort, base.Effort), Fast: m.Fast || base.Fast}
}

// Pick chooses the model and effort for a thread. From weakest to strongest: the action's, then the issue's
// `model:<x>` and `effort:<y>` labels. A label value that valid rejects is skipped, and ignored says why, a sentence
// per label. The efforts are those of the model picked, so an effort of the action's that it does not take goes. A
// thread for no issue passes an empty action and no labels.
func Pick(action Action, labels []string, valid func(model, effort string) error) (m Model, ignored []string) {
	model, badModels := pickLabel(labels, "model:", func(v string) error { return valid(v, "") })
	picked := cmp.Or(model, action.Model)
	effort, badEfforts := pickLabel(labels, "effort:", func(v string) error { return valid(picked, v) })
	if valid(picked, action.Effort) != nil {
		action.Effort = ""
	}
	return Model{Model: model, Effort: effort}.over(Model{Model: action.Model, Effort: action.Effort}), slices.Concat(badModels, badEfforts)
}

// pickLabel is the value of the first label with the prefix that valid takes, and why each one it rejects is skipped.
func pickLabel(labels []string, prefix string, valid func(string) error) (value string, ignored []string) {
	for _, l := range labels {
		v, ok := strings.CutPrefix(l, prefix)
		if !ok {
			continue
		}
		if err := valid(v); err != nil {
			ignored = append(ignored, fmt.Sprintf("%s is ignored: %v", l, err))
			continue
		}
		value = cmp.Or(value, v)
	}
	return value, ignored
}
