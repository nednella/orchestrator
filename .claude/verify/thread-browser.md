# Thread browser

## What exists

Each thread can have one window in its project's Chrome for Testing, labelled `[<project> · <n> <title>]`, which the `browser` tool opens and the thread drives with `agent-browser`. The row's `browser` flag and the right panel's Browser view show it. A thread that stops running loses its window, except a child the app puts to sleep once its result went to its parent: that window stays open until the owner closes it, the child is deleted or its clean-up runs, and a wake keeps the child's agent-browser bound to it. The owner's Sleep closes it.

## How a user reaches it

A thread calls the `browser` tool with `open`; the owner sees the window, and the Browser view in the right panel (B) with its close button. A child is a card in its parent's chat.

## How to drive it

The real app in a browser, isolated as the README says, with `ORCHESTRATOR_AGENT_BROWSER` set to the bundle's `Contents/Helpers/agent-browser` when you run a bare copy of the binary. Start a Read parent on haiku with `NewThread`, and delegate a child by sending `delegate` to the binary's `mcp` command with the env of the parent's `<id>.mcp.json`. Open a page as the child the same way, with the `browser` tool and the child's own `.mcp.json`: wake it first with `WakeThread` if it is asleep. Send the child a message with `ChatSend`; once its turn ends it goes to sleep. `browser.Service/BrowserState` says whether the window is open, and `<data>/agent-browser/<token>.target` names the tab the thread's agent-browser is bound to.

## What goes wrong

- A delegated child answers fast and sleeps before you can open its window: wake it, open the window, then send it a message.
- The window closes on a goroutine after the sleep: read `BrowserState` a few seconds after the row shows `settled`.
- tmux puts its socket under `TMPDIR`: stop the test server with the same `TMPDIR` the app ran with.
- A thread's own `TMPDIR` is too long for the test harness's sockets: run `go test` with `TMPDIR` in `/tmp`.
