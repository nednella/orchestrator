# PR updates

## What exists

A thread whose branch has a PR gets one built-in message when a fetch finds news on that PR: new comments or reviews, failing checks on a new commit with the names of the checks, and a conflict with the base branch. One fetch that finds several events sends one message that lists them all. Comments on a draft PR count as seen and send nothing; failing checks and conflicts on a draft are still sent. The text is `internal/prompts/pr-update.md` with one line file per event; no config key changes it. An older config's `pr_review_command`, `pr_checks_command`, `pr_conflict_command`, `pr_review_drafts` and `pr_watch_method` still load, and the app's next save of the config removes them.

## How a user reaches it

The owner does nothing: the app fetches each tracked PR every minute and on each turn end, and the project's watcher fetches between those. The message shows in the thread's chat as a message from orchestrator.

## How to drive it

A real PR needs a real GitHub repository, so drive the message through the apptest suite, which runs the whole app with a fake `gh`: `go test -race -tags stub -run 'TestOneFetchWithSeveralEventsSendsOneUpdate|TestDraftCommentsAreSeenButSendNoReviewPrompt|TestFailingChecksWakeOncePerCommit|TestConflictWakesOncePerCommit' ./desktop/threads/`. Drive the config side in the real app, isolated as the README says: write a config whose project holds the old keys, start the app, call `/__call/settings.Service/SetKeepAwake` with `[false]`, and read the config file.

## What goes wrong

- A comment line right above a removed key goes with it on save, since YAML ties a comment to the key below it.
- A test that builds a `PR` with failing checks but no `FailedChecks` gets no checks line: in real data `Checks` is `failing` only when a check failed.
- A thread's own `TMPDIR` is too long for the test harness's sockets: run `go test` with `TMPDIR` in `/tmp`.
