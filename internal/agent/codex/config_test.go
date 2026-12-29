package codex

import (
	"testing"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/codex/codextest"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/host"
)

func TestTheConfigOfAThread(t *testing.T) {
	t.Parallel()
	for method, l := range map[string]agent.Launch{"thread/start": {Effort: "low"}, "thread/resume": {Effort: "low", Resume: codextest.Thread}} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			r := start(t, l, nil)
			r.untilKind(chat.KindInit)
			config := paramsOf(t, r.wrote(method)[0])["config"].(map[string]any)
			delete(config, "shell_environment_policy")
			want := `{"agents.enabled":false,"allow_login_shell":false,"features.apps":false,"features.default_mode_request_user_input":true,"features.goals":false,` +
				`"features.shell_snapshot":false,"features.write_stdin_approval":true,"model_reasoning_effort":"low"}`
			if got := object(config); got != want {
				t.Errorf("the config is %s\nwant %s", got, want)
			}
		})
	}
}

func TestTheAppsVariablesReachEachCommand(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, nil, func(c *host.Config) {
		c.Env = append(c.Env, "PATH=/first", "PATH=/app/bin:/usr/bin", "TMPDIR=/tmp/t", "ORCHESTRATOR_THREAD=p/1", "GH_TOKEN=", "GITHUB_TOKEN=", "GH_CONFIG_DIR=/gh",
			"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=include.path", "GIT_TERMINAL_PROMPT=0", "AGENT_BROWSER_SESSION=s", "OPENAI_API_KEY=owner", "AWS_SECRET=owner", "PATHS=x")
	})
	r.untilKind(chat.KindInit)
	policy := paramsOf(t, r.wrote("thread/start")[0])["config"].(map[string]any)["shell_environment_policy"].(map[string]any)
	if got := object(policy["include_only"]); got != "[]" {
		t.Errorf("include_only is %s", got)
	}
	set := policy["set"].(map[string]any)
	for name, want := range map[string]any{
		"PATH": "/app/bin:/usr/bin", "TMPDIR": "/tmp/t", "ORCHESTRATOR_THREAD": "p/1", "GH_TOKEN": "", "GITHUB_TOKEN": "", "GH_CONFIG_DIR": "/gh",
		"GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "include.path", "GIT_TERMINAL_PROMPT": "0", "AGENT_BROWSER_SESSION": "s",
		"OPENAI_API_KEY": nil, "AWS_SECRET": nil, "PATHS": nil,
	} {
		if set[name] != want {
			t.Errorf("%s is %v, want %v", name, set[name], want)
		}
	}
}
