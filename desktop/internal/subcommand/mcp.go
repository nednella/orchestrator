package subcommand

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/nednella/orchestrator/internal/control"
	"github.com/nednella/orchestrator/internal/mcp"
	"github.com/nednella/orchestrator/internal/version"
)

const (
	notInAThread = "orchestrator tools work only inside an orchestrator thread"
	waitSlice    = time.Minute
	// A slice's control call outlasts the slice, so the app answers before the call times out.
	waitSliceCall    = 65 * time.Second
	defaultWaitLimit = 300
	maxWaitLimit     = 3600
	// limitMargin is how long before the agent ends a wait itself the wait answers.
	limitMargin = 15 * time.Second
	// browserTimeoutMs is how long the app may spend on a browser call: a page load can take 30 seconds.
	browserTimeoutMs = 75_000
	// An answer that comes well before its slice ends, as while the app starts, is asked again after a pause that
	// doubles each time, up to waitPauseMost.
	waitPauseFirst = 500 * time.Millisecond
	waitPauseMost  = 8 * time.Second
)

// newMCPCmd serves the orchestrator tools to the agent that started it, over stdin and stdout.
func newMCPCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "mcp",
		Short:  "Serve the orchestrator tools over MCP (called by Claude)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// The app that started this server names its control socket; the server has no other way to find one.
			socket := os.Getenv(mcp.ControlEnv)
			// The token comes from the environment of this process only; Claude's own environment never holds it.
			token := os.Getenv(mcp.TokenEnv)
			limit, _ := time.ParseDuration(os.Getenv(mcp.LimitEnv))
			call := func(ctx context.Context, tool string, input json.RawMessage) (string, error) {
				if token == "" || socket == "" {
					return "", errors.New(notInAThread)
				}
				switch tool {
				case "wait":
					return waitInSlices(ctx, socket, token, input, limit)
				case "delegate", "issue", "send":
					// They may make a worktree and start or wake an agent, which takes its time to begin a session.
					return orchestrate(ctx, socket, token, tool, input, nil, control.MaxTimeout)
				case "browser":
					return orchestrate(ctx, socket, token, tool, input, nil, browserTimeoutMs*time.Millisecond)
				}
				return orchestrate(ctx, socket, token, tool, input, nil, 0)
			}
			return mcp.Serve(cmd.Context(), mcp.Info{Name: "orchestrator", Version: version.Version}, mcp.Tools(), call, cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}
}

// orchestrate sends one tool call as the thread the token names. It sends no thread or project:
// the app takes both from the token.
func orchestrate(ctx context.Context, socket, token, tool string, input json.RawMessage, opts map[string]string, timeout time.Duration) (string, error) {
	o := map[string]string{"input": string(input)}
	for k, v := range opts {
		o[k] = v
	}
	resp, err := control.Call(ctx, socket, control.Request{
		Cmd: "orchestrate", Token: token, Args: []string{tool}, Opts: o, TimeoutMs: int(timeout.Milliseconds()),
	})
	if err != nil {
		return "", err
	}
	if !resp.OK {
		return "", errors.New(resp.Error)
	}
	return resp.Out, nil
}

// waitInSlices asks the app to wait one slice at a time until the thread is done or the limit passes,
// so no control call outlasts control.MaxTimeout. With a limit, how long the agent lets the call run, it answers before
// that.
func waitInSlices(ctx context.Context, socket, token string, input json.RawMessage, limit time.Duration) (string, error) {
	var in struct {
		TimeoutSeconds int `json:"timeout_seconds"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return "", errors.New("wait needs a JSON object")
	}
	if in.TimeoutSeconds <= 0 {
		in.TimeoutSeconds = defaultWaitLimit
	}
	if in.TimeoutSeconds > maxWaitLimit {
		return "", errors.New("timeout_seconds is at most 3600")
	}
	timeout := time.Duration(in.TimeoutSeconds) * time.Second
	if limit > 0 {
		timeout = min(timeout, limit-limitMargin)
	}
	deadline := time.Now().Add(timeout)
	pause := waitPauseFirst
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		slice := min(waitSlice, time.Until(deadline))
		slice = max(slice, time.Millisecond)
		opts := map[string]string{"slice_ms": strconv.FormatInt(slice.Milliseconds(), 10), "until_ms": strconv.FormatInt(deadline.UnixMilli(), 10)}
		asked := time.Now()
		out, err := orchestrate(ctx, socket, token, "wait", input, opts, waitSliceCall)
		if err != nil {
			return "", err
		}
		var answer struct {
			Done bool   `json:"done"`
			Text string `json:"text"`
		}
		if err := json.Unmarshal([]byte(out), &answer); err != nil {
			return "", errors.New("the app's answer to wait was not understood")
		}
		// The app is given whole milliseconds, so a slice can end just short of the deadline.
		if answer.Done || time.Until(deadline) < time.Millisecond {
			return answer.Text, nil
		}
		if time.Since(asked) >= slice/2 {
			pause = waitPauseFirst
			continue
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(min(pause, time.Until(deadline))):
		}
		pause = min(2*pause, waitPauseMost)
	}
}
