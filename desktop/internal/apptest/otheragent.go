package apptest

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/gob"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/nednella/orchestrator/desktop/internal/subcommand"
	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agent/claude"
)

// OtherAgent is an agent beside Claude, other by name: it runs as the stand-in claude does, its models' ids start with
// "other/", it says of no file that it writes the conversation to it, and it has the features of Can.
// Its haiku takes the effort low alone. NoModels is why it cannot give its models, nil when it can, and Effort the one its
// settings give a thread.
type OtherAgent struct {
	claude.Provider
	Can      agent.Capabilities
	NoModels error
	Effort   string
}

func (OtherAgent) Name() string                       { return "other" }
func (OtherAgent) Label() string                      { return "Other" }
func (o OtherAgent) Capabilities() agent.Capabilities { return o.Can }
func (OtherAgent) Transcript(string, string) string   { return "" }

func (o OtherAgent) Models(ctx context.Context) ([]agent.Model, error) {
	if o.NoModels != nil {
		return nil, o.NoModels
	}
	models, err := o.Provider.Models(ctx)
	models = slices.Clone(models)
	for i := range models {
		models[i].ID = "other/" + models[i].ID
		if models[i].ID == "other/haiku" {
			models[i].Efforts = models[i].Efforts[:1]
		}
	}
	return models, err
}

func (o OtherAgent) ValidModel(model, effort string) error {
	models, _ := o.Models(context.Background())
	return agent.CheckModel("Other", models, model, effort)
}

func (o OtherAgent) Fill(_ string, l agent.Launch) agent.Launch {
	l.Effort = cmp.Or(l.Effort, o.Effort)
	return l
}

func (o OtherAgent) Command(l agent.Launch) []string {
	l.Model = strings.TrimPrefix(l.Model, "other/")
	return o.Provider.Command(l)
}

// otherHostEnv is set for a test binary that is started as the host of a thread of an OtherAgent. It holds what the
// agent can do.
const otherHostEnv = "ORCHESTRATOR_TEST_OTHER_AGENT"

// withOtherHost is a stand-in for the app's binary that runs the hosts of the agent other in the test binary, since the
// app's knows only the agents it is built with. It runs everything else as binary does.
func (h *Harness) withOtherHost(t *testing.T, binary string, other OtherAgent) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var can bytes.Buffer
	if err := gob.NewEncoder(&can).Encode(other.Can); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(h.State, "with-other")
	script := fmt.Sprintf(`#!/bin/sh
case " $* " in
  *" --provider %s "*) %s=%s exec %q "$@" ;;
esac
exec %q "$@"
`, other.Name(), otherHostEnv, base64.StdEncoding.EncodeToString(can.Bytes()), self, binary)
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

// runOtherHost runs the host command of the test binary's arguments with an OtherAgent that can do what can encodes.
func runOtherHost(can string) int {
	os.Unsetenv(otherHostEnv)
	var other OtherAgent
	if err := gob.NewDecoder(base64.NewDecoder(base64.StdEncoding, strings.NewReader(can))).Decode(&other.Can); err != nil {
		fmt.Fprintln(os.Stderr, "reading what the other agent can do:", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	host := subcommand.HostCmd(func(string) (agent.Connector, error) { return other, nil })
	host.SetArgs(os.Args[2:])
	if err := host.ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "orchestrator:", err)
		return 1
	}
	return 0
}
