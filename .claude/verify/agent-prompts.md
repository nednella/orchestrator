# Agent prompts

## What exists

The texts in `internal/prompts/*.md` that orchestrator gives an agent: `base.md`, `github.md` and the texts for some threads (`read.md`, `child.md`, `fork.md` and the others) go into Claude's `--append-system-prompt` at each start and wake (an orchestrator gets `orchestrator.md` in place of `read.md`, and its host runs with `--plan-only`, which answers `ExitPlanMode` with `plan-only.md`), and each `tool-<name>.md` is the description of an orchestrator tool. The owner never sees them in the app.

## How a user reaches it

Through the agent only: a thread's Claude reads the system prompt and the tools' descriptions, and acts on them.

## How to drive it

- The system prompt: a scratch Go test on `apptest` that starts a thread (and a child with `delegate`) and reads the stand-in claude's arguments after `--append-system-prompt`, as `systemPrompt` in `desktop/orchestration/delegate_test.go` does. Run it with `TMPDIR` in `/tmp` and the isolation env, then delete it.
- A tool's description: build the binary (`go build -tags stub -o <tmp>/orc ./desktop`) and send `orchestrator mcp` `initialize`, `notifications/initialized` and `tools/list` over stdin, with throwaway `ORCHESTRATOR_CONTROL` and `ORCHESTRATOR_MCP_TOKEN`; `tools/list` needs no app.

## What goes wrong

- `prompts_test.go` pins each text by its hash and keeps `base.md` between 150 and 300 words and free of the strings it lists as other texts', such as `delegate` or `track` in backticks: a change to a text updates its hash there on purpose.
- `desktop/frontend/src/questionPreview.test.ts` reads `base.md` for the theme variables it must name.
- A thread gets the texts at its start or wake: a running thread keeps the ones it started with.
- `temp-branch.md` goes only to a thread whose branch is still its temporary `thread-<token>`: a thread that renamed it with `branch` keeps the line until it wakes, and a child or an issue thread never gets it. To see a real thread call `branch` before its commit, run the app isolated with a Full access thread on haiku, ask it to change a file and commit, and read the tool calls in its chat log under the data folder's `<key>/chats/`.
