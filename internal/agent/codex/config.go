package codex

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	// maxRules is how much of the project's rules files codex reads. Its own limit cuts what is over 32 KiB.
	maxRules = 256 << 10
	// claudeRules is the rules file of a project that codex does not read by itself.
	claudeRules = "CLAUDE.md"
	// gitFolder is what marks the folder of a project, for codex and for readsClaudeRules.
	gitFolder = ".git"
)

// config is what the thread sets over the owner's own config.toml. It goes over stdin, so that the token of the
// orchestrator server is on no command line.
func (c *connection) config() map[string]any {
	config := map[string]any{
		"model_reasoning_effort": c.effort,
		// The owner's login files and a snapshot of their shell would put another gh before the app's.
		"allow_login_shell":       false,
		"features.shell_snapshot": false,
		// A goal starts a turn by itself when its thread resumes.
		"features.goals": false,
		// The connectors of the owner's account would reach their other services.
		"features.apps":  false,
		"agents.enabled": true,
		// One set of the tools for subagents at every model, whose limit counts the thread's own agent too.
		"features.multi_agent_v2": map[string]any{"enabled": true, "max_concurrent_threads_per_session": maxSubagents + 1},
		// The mail of a subagent would start a turn of codex's own after the thread's work has ended.
		"features.wake_on_agent_messages": false,
		// Without it codex asks its questions only in its plan mode.
		"features.default_mode_request_user_input": true,
		// Codex hides that tool inside its script tool, where a model finds only request_user_input_async, which asks nobody.
		"features.code_mode.direct_only_tool_namespaces": []string{"message_user"},
		// Input for a command that runs outside the sandbox does what a command of its own would.
		"features.write_stdin_approval": true,
		"shell_environment_policy":      map[string]any{"set": appVariables(c.start.Env), "include_only": []string{}},
		"project_doc_max_bytes":         maxRules,
		// The owner's own may name a folder above the project, whose rules files codex would read too.
		"project_root_markers": []string{gitFolder},
	}
	if readsClaudeRules(c.start.Dir) {
		config["project_doc_fallback_filenames"] = []string{claudeRules}
	}
	if s := c.server; s.Name != "" {
		config["mcp_servers"] = map[string]any{s.Name: map[string]any{
			"command": s.Command, "args": append([]string{}, s.Args...), "env": s.Env,
			// A wait may take an hour.
			"tool_timeout_sec": 3700, "startup_timeout_sec": 30, "required": true,
			// The host answers for these tools, so codex must ask for each call.
			"default_tools_approval_mode": "prompt",
			// In a script of the model's a long call would have the model poll it.
			"omit_tools_from": []string{"code_mode", "deferred"},
		}}
	}
	return config
}

// appVariables are the ones of env that make a command the thread's: its way to GitHub, its browser and its marks. The
// owner's config may leave out or set variables of the same names.
func appVariables(env []string) map[string]string {
	set := map[string]string{}
	for _, variable := range env {
		name, value, _ := strings.Cut(variable, "=")
		if slices.Contains([]string{"PATH", "TMPDIR", "GITHUB_TOKEN", "GIT_TERMINAL_PROMPT"}, name) ||
			slices.ContainsFunc([]string{"ORCHESTRATOR_", "GH_", "GIT_CONFIG_", "AGENT_BROWSER_"}, func(prefix string) bool { return strings.HasPrefix(name, prefix) }) {
			set[name] = value
		}
	}
	return set
}

// readsClaudeRules reports whether codex may read the CLAUDE.md files of the project that dir is in, where a folder has
// no AGENTS.md. It reads one in each folder from the project's to dir and follows links, and what it reads goes to OpenAI
// unasked, so no CLAUDE.md may be a link out of the project.
func readsClaudeRules(dir string) bool {
	top := projectOf(dir)
	root, err := os.OpenRoot(top)
	if err != nil {
		return false
	}
	defer root.Close()
	for folder := dir; ; folder = filepath.Dir(folder) {
		file, err := filepath.Rel(top, filepath.Join(folder, claudeRules))
		if err != nil {
			return false
		}
		if _, err := root.Stat(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false
		}
		if folder == top {
			return true
		}
	}
}

// projectOf is the folder codex takes for the project of dir: the nearest one with a .git, or dir itself.
func projectOf(dir string) string {
	for folder := dir; ; folder = filepath.Dir(folder) {
		if _, err := os.Lstat(filepath.Join(folder, gitFolder)); err == nil {
			return folder
		}
		if folder == filepath.Dir(folder) {
			return dir
		}
	}
}
