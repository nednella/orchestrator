package subcommand

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/host"
)

// HostCmd is what each thread's tmux pane runs: it starts the agent headless, keeps the chat log and
// serves the thread's socket. The agent is in its own process group, so a Ctrl-C in the pane reaches only this process:
// SIGINT interrupts the agent's turn. SIGTERM cancels the run, and so does SIGHUP, through the context main gives every
// command. connector finds the agent of the name --provider gives.
func HostCmd(connector func(name string) (agent.Connector, error)) *cobra.Command {
	var logPath, socket, provider, launchPath, model string
	var planOnly, fresh bool
	cmd := &cobra.Command{
		Use:    "host --log <path> --socket <path> [--provider <name>] [--launch <path>] [--plan-only] [--fresh] [--model <id>] -- <command> [args...]",
		Short:  "Run an agent headless and serve its chat (called by the app)",
		Hidden: true,
		Args:   cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			runs, err := connector(provider)
			if err != nil {
				return err
			}
			var launch agent.Launch
			if launchPath != "" {
				if launch, err = agent.ReadLaunch(launchPath); err != nil {
					return err
				}
			}
			dir, err := os.Getwd()
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGTERM)
			defer stop()
			interrupts := make(chan os.Signal, 1)
			signal.Notify(interrupts, os.Interrupt)
			defer signal.Stop(interrupts)
			return host.Run(ctx, host.Config{
				Log:        logPath,
				Socket:     socket,
				Dir:        dir,
				Agent:      runs,
				Argv:       args,
				Env:        os.Environ(),
				Echo:       cmd.OutOrStdout(),
				Interrupts: interrupts,
				PlanOnly:   planOnly,
				Launch:     launch,
				Fresh:      fresh,
				Model:      model,
			})
		},
	}
	cmd.Flags().StringVar(&logPath, "log", "", "chat log file")
	cmd.Flags().StringVar(&socket, "socket", "", "unix socket to serve")
	cmd.Flags().StringVar(&provider, "provider", "", "the agent to run, claude when not given")
	cmd.Flags().StringVar(&launchPath, "launch", "", "file with what the thread starts with, for an agent whose command line cannot carry it")
	cmd.Flags().BoolVar(&planOnly, "plan-only", false, "keep the agent in plan mode, as an orchestrator runs")
	cmd.Flags().BoolVar(&fresh, "fresh", false, "the agent begins a new conversation in a thread that changed its agent")
	cmd.Flags().StringVar(&model, "model", "", "the model the owner changed the thread to with this run, for the chat log")
	cmd.MarkFlagRequired("log")
	cmd.MarkFlagRequired("socket")
	return cmd
}
