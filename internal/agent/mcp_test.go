package agent

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"testing"
)

func TestReadMCPServer(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "mcp.json")
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const config = `{"mcpServers":{"orchestrator":{"command":"/bin/orc","args":["mcp"],"env":{"ORCHESTRATOR_MCP_TOKEN":"secret"}}}}`
	write(path, config)
	s, err := ReadMCPServer(path)
	if err != nil {
		t.Fatal(err)
	}
	want := MCPServer{Name: s.Name, Command: "/bin/orc", Args: []string{"mcp"}, Env: map[string]string{"ORCHESTRATOR_MCP_TOKEN": "secret"}}
	if !reflect.DeepEqual(s, want) || !regexp.MustCompile(`^orchestrator-[0-9a-f]{8}$`).MatchString(s.Name) {
		t.Errorf("server = %+v", s)
	}
	if again, err := ReadMCPServer(path); err != nil || again.Name != s.Name {
		t.Errorf("the name of a second run = %q, %v", again.Name, err)
	}
	other := path + "2"
	write(other, config)
	if o, err := ReadMCPServer(other); err != nil || o.Name == s.Name {
		t.Errorf("the name of another thread = %q, %v", o.Name, err)
	}
	for _, text := range []string{`{"mcpServers":{"own":{"command":"x"}}}`, "no JSON"} {
		write(path, text)
		if s, err := ReadMCPServer(path); err == nil {
			t.Errorf("%s gives %+v", text, s)
		}
	}
	if _, err := ReadMCPServer(path + "3"); err == nil {
		t.Error("no file is no error")
	}
}
