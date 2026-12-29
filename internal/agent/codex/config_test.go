package codex

import (
	"os"
	"path/filepath"
	"strings"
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
			want := `{"agents.enabled":true,"allow_login_shell":false,"features.apps":false,"features.code_mode.direct_only_tool_namespaces":["message_user"],"features.default_mode_request_user_input":true,"features.goals":false,` +
				`"features.multi_agent_v2":{"enabled":true,"max_concurrent_threads_per_session":4},"features.shell_snapshot":false,"features.wake_on_agent_messages":false,"features.write_stdin_approval":true,"model_reasoning_effort":"low",` +
				`"project_doc_fallback_filenames":["CLAUDE.md"],"project_doc_max_bytes":262144,"project_root_markers":[".git"]}`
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

func TestTheRulesFilesOfAProject(t *testing.T) {
	t.Parallel()
	outside := filepath.Join(t.TempDir(), "private.md")
	if err := os.WriteFile(outside, []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A file is a path with its text, or with where it leads after "->".
	for name, tt := range map[string]struct {
		files []string
		dir   string
		want  bool
	}{
		"none":                               {nil, ".", true},
		"a CLAUDE.md":                        {[]string{"CLAUDE.md", "rules"}, ".", true},
		"a link in the project":              {[]string{"CLAUDE.md", "->docs/rules.md", "docs/rules.md", "rules"}, ".", true},
		"a link to nothing in the project":   {[]string{"CLAUDE.md", "->docs/rules.md"}, ".", true},
		"a link out of the project":          {[]string{"CLAUDE.md", "->" + outside}, ".", false},
		"a relative link out of it":          {[]string{"CLAUDE.md", "->../private.md"}, ".", false},
		"a link to a link out of it":         {[]string{"CLAUDE.md", "->a.md", "a.md", "->" + outside}, ".", false},
		"a link out of it above the folder":  {[]string{"CLAUDE.md", "->" + outside, "sub/a", ""}, "sub", false},
		"a link out of the folder but in it": {[]string{"docs/rules.md", "rules", "sub/CLAUDE.md", "->../docs/rules.md"}, "sub", true},
		"a folder that is a link out of it":  {[]string{"docs", "->" + filepath.Dir(outside), "CLAUDE.md", "->docs/private.md"}, ".", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			project := t.TempDir()
			write(t, filepath.Join(project, ".git"), "gitdir: elsewhere")
			for i := 0; i < len(tt.files); i += 2 {
				write(t, filepath.Join(project, tt.files[i]), tt.files[i+1])
			}
			if got := readsClaudeRules(filepath.Join(project, tt.dir)); got != tt.want {
				t.Errorf("codex reads it: %v, want %v", got, tt.want)
			}
		})
	}
	t.Run("a folder in no repository", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		write(t, filepath.Join(dir, "sub/CLAUDE.md"), "->../rules.md")
		if readsClaudeRules(filepath.Join(dir, "sub")) {
			t.Error("codex reads a file out of the folder")
		}
	})
}

func write(t *testing.T, file, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	var err error
	if to, link := strings.CutPrefix(text, "->"); link {
		err = os.Symlink(to, file)
	} else {
		err = os.WriteFile(file, []byte(text), 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// This repository's own rules must fit.
func TestTheRulesOfThisRepositoryFit(t *testing.T) {
	t.Parallel()
	info, err := os.Stat("../../../AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() > maxRules {
		t.Errorf("AGENTS.md has %d bytes, and codex reads %d", info.Size(), maxRules)
	}
}

func TestAThreadLeavesALinkOutOfTheProjectOut(t *testing.T) {
	t.Parallel()
	r := start(t, agent.Launch{}, nil, func(c *host.Config) {
		c.Dir = t.TempDir()
		write(t, filepath.Join(c.Dir, "CLAUDE.md"), "->/etc/hosts")
	})
	r.untilKind(chat.KindInit)
	if got := paramsOf(t, r.wrote("thread/start")[0])["config"].(map[string]any)["project_doc_fallback_filenames"]; got != nil {
		t.Errorf("codex falls back to %v", got)
	}
}
