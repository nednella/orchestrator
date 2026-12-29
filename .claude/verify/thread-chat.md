# Thread chat

## What exists

A thread shows its chat in the centre instead of its terminal: a column of the user's messages (right, in a raised box, as markdown that keeps each new line and shows a typed tag as text), Claude's replies as markdown, and small centred lines for notices, work, approvals, questions and plans (the cards for these come later). The list is virtualised. A thread opens at the bottom, follows a streaming reply while the reader is at the bottom (within 48 px), and stops following when the reader scrolls up; a "Jump to latest" pill then shows once new items arrive below. Each thread keeps where it was left, in memory, for the latest 20 threads. A turn's steps show as a rail: each thought (hollow dot, its first paragraph, a click opens the whole block) or message (solid dot) with the tool calls after it as one line ("Ran 2 commands · Read 1 file", red when a call failed, spinning while one runs, a click opens a row per call, and an edit counts its lines, "+1 −0" for a new file of one line); the live thought has an orange dot. A finished turn folds the rail under "Worked for", and a subagent card shows its steps the same way. A selection inside one message shows a Quote pill over it, which quotes the text in the composer.

## How a user reaches it

Click a thread in the left sidebar, such as `#444 checkout route`. Selecting it puts the focus in its composer; click in the chat to scroll it with PageUp, PageDown and the arrow keys.

## How to drive it

`npx vite` in `desktop/frontend` serves the front end on `mock.ts`; add `?longchat` for a thread of about 500 items, and `?chatcases` to make `Where do we set the cache headers?` a thread with an empty chat and `#326 cart rounding` one whose chat log cannot be read. The scroll element is `section[data-panel="terminal"] .overflow-y-auto`, its rows carry `data-index`, the pill is `.chat-jump`. In `vite dev`, `(await import('/src/api.ts')).api.chatSend(id, text)` streams a mock reply over a second (it denies the waiting approval first). A message with `tools` runs three calls first, `slow` streams over eight seconds, so the live thought can be caught, and `agents` starts two subagents.

## What goes wrong

- The start-up toast at the bottom can cover the pill: hide or close it before a screenshot.
- Opening a thread under strict mode must still land at the bottom: the virtualizer writes its old offset when it takes its scroll element back.
- A scroll set from code fires a scroll event like a user's, so setting `scrollTop` up stops the follow.
- Check all three themes.
- The Quote pill is a `.chat-jump` too: find it by its text. It must show over the composer, the column grips and the minimap, and under a side panel opened over the thread. Drag-select a line, then wheel the chat so the line goes under the composer. Its background must be opaque, also on hover, so the text under it does not show through: check it over a line of text in a dark and a light theme, and wait out its colour transition after a theme change.
- An image the chat opens must cover the whole window, the thread details card too, also from a side chat in a panel opened over the thread: its viewer lives under `body`.
- To test how a user's markdown message shows, paste it: the composer's editor escapes some typed characters. Send `.ProseMirror` a `paste` event with the text, then press Enter.
- A rail line that starts in empty space: a run of calls with no thought before it has no dot and no line.
