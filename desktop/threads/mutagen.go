package threads

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/nednella/orchestrator/internal/folder"
	"github.com/nednella/orchestrator/internal/util"
)

type mutagenSession struct {
	Name  string          `json:"name"`
	Alpha mutagenEndpoint `json:"alpha"`
	Beta  mutagenEndpoint `json:"beta"`
}

type mutagenEndpoint struct {
	Protocol string `json:"protocol"`
	Path     string `json:"path"`
}

// synced says why a mutagen sync session keeps the worktree at path: an end of it on this Mac is the worktree or a
// folder in it. With that folder gone, mutagen halts the session on a root deletion, which can also empty the other
// end. It is "" when no session has such an end, or mutagen is not installed.
func (l *Lifecycle) synced(ctx context.Context, dir, path string) string {
	out, err := l.run(ctx, dir, "mutagen", "sync", "list", "--template", "{{ json . }}")
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return ""
	case err != nil:
		return "mutagen could not list its sync sessions: " + util.FirstLine(err.Error())
	}
	var sessions []mutagenSession
	if text := strings.TrimSpace(string(out)); text != "" {
		if err := json.Unmarshal([]byte(text), &sessions); err != nil {
			return "orchestrator could not read mutagen's sync sessions: " + err.Error()
		}
	}
	for _, s := range sessions {
		for _, end := range []mutagenEndpoint{s.Alpha, s.Beta} {
			if end.Protocol == "local" && end.Path != "" && folder.Inside(end.Path, path) {
				return fmt.Sprintf("the mutagen sync session %s uses this worktree", s.Name)
			}
		}
	}
	return ""
}
