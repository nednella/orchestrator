package claude

import (
	"slices"
	"strings"

	"github.com/nednella/orchestrator/internal/agent"
)

// Headless runs `claude -p`, which uses the login of the claude command.
var Headless = agent.Headless{
	Name:  "claude",
	Check: []string{"claude", "auth", "status"},
	Argv: func(prompt string) []string {
		return []string{"claude", "-p", prompt, "--allowedTools", "WebSearch WebFetch"}
	},
	Env: func(environ []string) []string {
		exact := []string{"PATH", "HOME", "USER", "LOGNAME", "TMPDIR", "LANG", "LC_ALL", "SSL_CERT_FILE", "NODE_EXTRA_CA_CERTS",
			"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy", "GOOGLE_APPLICATION_CREDENTIALS"}
		prefixes := []string{"ANTHROPIC_", "CLAUDE_", "AWS_", "CLOUD_ML_", "VERTEX_"}
		var out []string
		for _, kv := range environ {
			name, _, _ := strings.Cut(kv, "=")
			if slices.Contains(exact, name) || slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(name, p) }) {
				out = append(out, kv)
			}
		}
		return out
	},
}
