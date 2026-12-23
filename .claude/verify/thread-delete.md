# Thread delete

## What exists

Delete is last in a thread's right-click menu, on a settled row's second line and in a child card's menu in its parent's chat. It asks first in the confirm modal: what goes, the branch that stays, the asleep children that go with it under "Its asleep children go too:", and a ticked "Also delete its worktree" box only when a worktree orchestrator made may go. When the thread's branch is one orchestrator made, with no commit and no copy on origin, the box reads "Also delete its worktree and its empty branch <b>" and a Delete with it ticked deletes the branch too; when the worktree went before, as after a clean-up, the body says "The branch <b> has no commits, so it goes too." When a check that needs no network already keeps the worktree, as an uncommitted file does, the box starts unticked and the reason shows under it. A delete the app would refuse, as while a child of the thread runs, opens no confirm: the refusal shows as an error toast at once and nothing goes. A confirmed delete removes the rows of the thread and its asleep children at once; their state files and chat logs go after.

## How a user reaches it

Right-click a thread's row in the left sidebar and pick Delete. A child has no sidebar row while its parent is listed: its Delete is on its card in the parent's chat. The child rows of the Thread details card have no menu.

## How to drive it

The real app in a browser, isolated as the README says. A child needs a parent that calls the `delegate` tool: start a thread with `NewThread`, then run the binary's `mcp` command with the `env` of the thread's `<id>.mcp.json` (under the state folder's `hosts/`) and send it `initialize`, `notifications/initialized` and a `tools/call` of `delegate` over stdin. A Read child on haiku answers and goes to sleep; `WakeThread` makes it live again and `SettleThread` puts it back to sleep. `DeletePlan` over `/__call/threads.Service/DeletePlan` shows what the confirm will say, `refused` among it. Open the row's menu by dispatching a `contextmenu` event on the row's title button. Put a file in a sleeping thread's worktree to see the unticked box, with the reason in `DeletePlan`'s `kept`.

A worktree whose commits a PR took must go, also when the PR merged before the thread's latest wake. To see it, put a stand-in `gh` first on the app's PATH that answers `pr list` with a merged PR and its `headRefOid`, set `GH_TOKEN` to a made-up token so the app counts as connected, squash or rebase the branch onto the origin's `main` by hand and delete it there, let the app clean up, and wake the thread. A commit made after the merge, or a `gh` that fails, must still refuse the delete.

## What goes wrong

- A child that has just been put to sleep can still count as live for a second: read `DeletePlan` until `refused` is empty before you click Delete.
- A toast must show over the confirm and its backdrop, as over every modal.
- The mock (`npx vite`) refuses in `DeleteThread` and `DeletePlan` with its own copy of the sentence; check the real app for the Go side.
- After a Delete, check `git branch` in the project: the app's stderr has `orchestrator: deleted the empty branch <b> at <oid>` for each branch it took. A throwaway project needs an `origin` (a bare repo is enough) so that `origin/main` exists.
- A thread's own `TMPDIR` is too long for the test harness's sockets: run `go test` with `TMPDIR` in `/tmp`.
