# Antigravity connector

**What exists.** `orchestrator host --provider agy` runs Google's `agy acp` under the host. The app starts no such thread yet, so there is no UI for it.

**How to reach it.** Build the binary with `go build -tags stub`. Write a launch file (`agent.Launch` as JSON, 0600), for example `{"model":"agy/gemini-helium","effort":"low","access":"supervised"}`, and run `<binary> host --log <file> --socket <path> --provider agy --launch <file> -- agy acp` in a throwaway repository. The socket's folder must have mode 700 and a short path.

**How to drive it.** The socket takes one JSON line per connection: `{"op":"subscribe","after":0}` streams the chat's events, and `send`, `answer`, `interrupt`, `mode` and `hold` act on the thread (`internal/host/protocol.go`). Check a reply, an approval allowed, one denied by a message, an edit under `read`, a change to Full and back with no restart, a question, a stop, a message during a turn, four messages at once during a turn (each is answered, in order, and one `turn_end` comes after the last reply), a Send now straight after a message, a second stop within 100 ms (the message then runs once or not at all, and nothing runs once the thread is idle), a daemon (`IsDaemon true`), a denial with a reason and a new daemon in the turn agy starts when a daemon ends, and a resume. Each prompt uses the owner's quota: `agy usage` shows it.

**What goes wrong.** agy never asks for an edit inside its own `TMPDIR`, so give it one that does not hold the repository. In plan mode the model often declines to edit by itself; ask for a plan and then approve it to see the connector refuse the edit. A first event that is missing is often live text sent before the subscription, which no log holds.
