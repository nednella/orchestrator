# Thread list

## What exists

The left sidebar lists the project's threads as rows. A row shows the state icon, the title, the time since its last event (or how long it has worked) and, on a second line, the branch, the cost so far (`~$<cost>`, once the thread has used a token; its title gives the tokens), memory, clean-up mark and goal; a settled row has Wake and Delete there, and a waiting row shows its question with the answer buttons. The row of the open thread is marked selected. A row has no close button: a click on the open row's title closes the thread and shows the project's Home. Every click toggles, however fast, so a double-click opens the thread and closes it again. Pointing at a row for 600 ms shows the thread's hover card beside the sidebar: the machine with a table of Cost, Tokens and Memory under it, then the model, branch, PR and issue.

## How a user reaches it

It is always on screen in the left sidebar. Click anywhere on a row to open the thread, click it again to close it, and right-click a row for its menu. A click on a row's own buttons (Wake, Delete, an answer) does only that button's action.

## How to drive it

The rows are front-end only, so the mock (`npx vite` in `desktop/frontend`) shows them with seeded threads, the first one open. Drive it with a private copy of `scripts/cdp.mjs`; hover needs a step that sends `Input.dispatchMouseEvent` of type `mouseMoved`, which the script does not have. Find the rows with `.thread-row` (`data-selected` marks the open one) and their titles with `.thread-open`.

## What goes wrong

- A click on the open row's title closes it, so a click meant to hover or focus the selected row leaves the thread.
- The title's button covers the card with its `::after`, but the cost and memory (for their tooltips), the clean-up mark and, on a settled row, the dimmed text sit above it; the row's own click handler takes those clicks. A check by `elementFromPoint` alone finds a span there, not the button.
- Every mock thread has tokens, so the mock never shows a row or a card without a cost.
- The time and the working timer share the place at the row's right end: a change there must keep both visible on hover, on focus and under the list's keyboard cursor.
