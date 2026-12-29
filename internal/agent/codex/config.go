package codex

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
		// Input for a command that runs outside the sandbox does what a command of its own would.
		"features.write_stdin_approval": true,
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
