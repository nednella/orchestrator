package agent

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"

	"github.com/nednella/orchestrator/internal/mcp"
)

// MCPServer is the server of the orchestrator tools, as a thread's agent starts it. An agent names a tool by its server's
// name, which the owner's or the repository's own config may use too, so Name is one that no config holds: the tools
// under it are ours alone.
type MCPServer struct {
	Name    string            `json:"-"`
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
}

// Token is what lets the server act as the thread.
func (s MCPServer) Token() string { return s.Env[mcp.TokenEnv] }

// ReadMCPServer reads the server in the MCP config at path. The path is the thread's, so the name stays when the thread
// wakes.
func ReadMCPServer(path string) (MCPServer, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return MCPServer{}, fmt.Errorf("reading the MCP config: %w", err)
	}
	var config struct {
		Servers map[string]MCPServer `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return MCPServer{}, fmt.Errorf("reading the MCP config: %w", err)
	}
	s, ok := config.Servers[mcp.Server]
	if !ok {
		return MCPServer{}, fmt.Errorf("the MCP config %s has no server %s", path, mcp.Server)
	}
	s.Name = fmt.Sprintf("%s-%.4x", mcp.Server, sha256.Sum256([]byte(path)))
	return s, nil
}
