# Thread composer

## What exists

Under a thread's chat sits its composer, the same editor as Home's. Enter sends. While a turn runs, a message is queued and shows above the box with "Send now", and with nothing typed the send button is a red Stop that turns grey ("Stopping") until the turn ends or 10 s pass. Send now stops the turn with no "Stopped" notice: once that turn ends, the queued messages leave the queue and show in the chat as sent, under the working row, and Stop stays grey and Esc does nothing until Claude takes them in, about 1–3 s later. A message Claude does not take in shows as "Not sent: …". A plain Stop still ends the turn with "Stopped". While an approval, a question or a plan waits, the placeholder says what a message does to it, and the button reads "Deny and send". While a child's question shows at the end of a parent's chat, and the parent has no approval of its own, a line above the box says "Sends to <child> and skips its question", the button reads "Deny and send", and the message goes to that child, also while the parent's turn runs; the child's card goes, and the parent's chat gets nothing. While a send is unanswered the button spins, for at most 15 s; a send that fails puts its text back, after anything typed since. Esc in the chat or the composer stops a running turn once; on an idle thread it leaves the composer. The model and effort show read-only at the right. The text is kept per thread in local storage. Attached images are kept per thread while the app runs, so they stay through a switch to another thread and back; a reload drops them. A PR button on a thread's PR tab puts its sentence in the composer, unsent, and focuses it; orchestrator drafts (`manual` sending, PR wakes) land there too. A settled thread keeps its composer, and a message sent from it wakes the thread under its own id, which then takes the message; the chat goes on below the old one. A settled thread that ran in a terminal shows "This thread has settled" instead of the box.

## How a user reaches it

Click a thread in the left sidebar: the composer takes the focus, with the caret at the end of a saved draft. A subagent's view has no composer. The PR buttons are on the Details panel's PR tab of a thread whose PR needs attention (`#444 checkout route` in the mock).

## How to drive it

`npx vite` in `desktop/frontend`, with `?chatcases` so `Where do we set the cache headers?` is an idle thread. In the mock a message that says "slow" streams its reply over 8 s, which leaves time to queue another, press Esc or click Stop; a message that is just "exit" ends the thread. `#444 checkout route` waits on a Bash approval. With `?childask=question`, `checkout tests scratch` shows its child `Find the flaky checkout test`'s question at the end of its chat, in the flow as its own question would be; open the child from its card in the parent's chat to see the message land there. Attach an image with `agent-browser upload 'input[type=file]' <png>`; each attached image has a "Remove image" button. Opening a thread puts the focus in the editor (`.composer-editor`); the Stop button is `[data-stop]`. To hold or fail a send, replace `chatSend` on the `api` object from `await import('/src/api.ts')`.

## What goes wrong

- The mock ends a turn at once on a stop, so "Stopping" lasts a frame: read the button right after the click.
- The mock shows no gap between a Send now's turn end and Claude taking the message in, so the gap needs a real Claude: run the real app in a browser with a Full-access thread on Haiku (a Supervised one asks for the Bash call, and the queued message denies it). Claude Code blocks a foreground `sleep`; ask for `python3 -c 'import time; time.sleep(25)'` in the foreground. Sample the page every 50 ms from the click, and read the times of `interrupt`, `turn_end` and the `user` echo in the thread's chat log to place each sample in the gap.
- The editor itself marks every Esc handled, so a handler that skips handled keys never sees it.
- A settled row cannot be selected from the sidebar; a thread that settles while open shows the settled view.
- Check all three themes: the Stop fill is the danger colour.
