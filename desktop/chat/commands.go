package chat

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"sync"

	"github.com/nednella/orchestrator/internal/atomicfile"
	chatlog "github.com/nednella/orchestrator/internal/chat"
)

// Command is one slash command, as an agent lists them when it starts.
type Command struct {
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	ArgumentHint string   `json:"argumentHint"`
	Builtin      bool     `json:"builtin,omitempty"`
	Aliases      []string `json:"aliases,omitempty"`
}

// commandList is the list a thread of the project reported last, and when.
type commandList struct {
	At       int64     `json:"at"`
	Commands []Command `json:"commands"`
}

// commandLists keeps the latest command list that a thread of each project reported on each agent, by the agent's name in
// <dir>/<project>/commands.json, so that a project's new thread can offer them before its agent starts.
type commandLists struct {
	dir          string
	defaultAgent string

	mu     sync.Mutex
	latest map[string]map[string]commandList // each project's latest lists by agent, once read; a time can be later than the saved one
}

func newCommandLists(dir, defaultAgent string) *commandLists {
	return &commandLists{dir: dir, defaultAgent: defaultAgent, latest: map[string]map[string]commandList{}}
}

func (c *commandLists) path(project string) string {
	return filepath.Join(c.dir, project, "commands.json")
}

// keep saves the list a commands event of a thread of the project on the agent holds, unless the agent's latest one was
// reported later or is the same.
func (c *commandLists) keep(project, provider string, e chatlog.Event) {
	var commands []Command
	if err := json.Unmarshal(e.Input, &commands); err != nil {
		log.Printf("orchestrator: reading the commands of a thread of %s: %v", project, err)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	lists, ok := c.latest[project]
	if !ok {
		saved, err := c.readLocked(project)
		if err != nil {
			log.Printf("orchestrator: %v", err)
		}
		lists = saved
		c.latest[project] = lists
	}
	latest := lists[provider]
	if e.At <= latest.At {
		return
	}
	lists[provider] = commandList{At: e.At, Commands: commands}
	if !reflect.DeepEqual(commands, latest.Commands) {
		data, err := json.Marshal(lists)
		if err == nil {
			err = atomicfile.Write(c.path(project), data, 0o600)
		}
		if err != nil {
			lists[provider] = latest
			log.Printf("orchestrator: saving the commands of %s: %v", project, err)
		}
	}
}

// list is the project's saved commands of the agent, none when no thread of it has reported any.
func (c *commandLists) list(project, provider string) ([]Command, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	saved, err := c.readLocked(project)
	if err != nil {
		return nil, err
	}
	return append([]Command{}, saved[provider].Commands...), nil
}

// readLocked reads the project's saved lists. A file from before the lists were kept per agent holds one list, the
// default agent's. It needs mu.
func (c *commandLists) readLocked(project string) (map[string]commandList, error) {
	data, err := os.ReadFile(c.path(project))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]commandList{}, nil
	}
	var single commandList
	if err == nil && json.Unmarshal(data, &single) == nil && single.At != 0 {
		return map[string]commandList{c.defaultAgent: single}, nil
	}
	saved := map[string]commandList{}
	if err == nil {
		err = json.Unmarshal(data, &saved)
	}
	if err != nil {
		return map[string]commandList{}, fmt.Errorf("reading the commands of %s: %w", project, err)
	}
	return saved, nil
}
