# GitHub connection

## What exists

The app holds the owner's GitHub token in memory and sends the threads' gh and git on to GitHub (`desktop/github`). While it has none, a toast says "GitHub is not connected" with the reason and Retry, and a plug icon in the top bar does the same after the toast is closed. A thread's gh and git work without a token of their own, and the app refuses what is the owner's: merging, marking ready, requesting reviewers, and any push or most writes from a Read thread.

## How a user reaches it

It shows by itself at the start of an app that gets no token, and when GitHub refuses the token. The rest is reached through a thread that runs gh or git.

## How to drive it

- The message and Retry: the mock front end with `?notoken`. Its first Retry fails with a timeout, the second connects.
- The real app with no token: the isolation env, which has `ORCHESTRATOR_GITHUB=off`. A thread's `gh api user` then says GitHub is not connected.
- With the owner's token, reads only: leave `ORCHESTRATOR_GITHUB` out and start the bundle with `open -n -g --env …`, so 1Password names orchestrator-dev in its prompt. The owner must be at the Mac to approve it. Then run gh with `GH_CONFIG_DIR=<state>/github/app`.
- With no 1Password plugin: the same start with `--env HOME=<an empty folder>`. No prompt comes, and the message says to run `op plugin init gh`.
- The refusals: `go test -tags stub ./desktop/github`, which runs the real gh and git against a stand-in GitHub.
- Where a thread's git goes: `git ls-remote --get-url origin` with the environment of the thread's Claude. Started from a thread, the isolated app must not inherit its `GIT_CONFIG_*` variables: they include the live app's gitconfig, which then answers in place of the one under test.
- A lost connection, as after the Mac slept: `TestALostConnection` there resets or silences the connection to an HTTP/2 server behind a TCP relay.

## What goes wrong

- Started from a thread, the app must not inherit `GH_CONFIG_DIR` either: `gh auth token` then gives the live app's pass, and the app never asks 1Password. Start it with `env -i HOME="$HOME" PATH=… open …`.
- A locked Mac cannot show the 1Password prompt: the reason says so, and Retry works once it is unlocked.
- An app that a shell in tmux started makes 1Password name the terminal, not orchestrator.
- Just after the Mac wakes, a write such as `gh pr create` can fail with `connection reset by peer` or `client connection lost`: the app sends only reads again. Look on GitHub whether the write arrived before you run it again.
- A push fails with `could not read Username for 'https://github.com'`: the repository's owner is in no configured project's remotes, or its project was added after the thread's latest start or wake, and a rule in the owner's own git config wins. Add the project, then put the thread to sleep and wake it.
- With another app on the same state folder the socket is taken: the reason names it, and Retry opens it once the other app is closed.
