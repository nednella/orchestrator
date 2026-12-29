# Thread list

## What exists

The left sidebar lists the project's threads as rows. A row shows the state icon, the title, the time since its last event (or how long it has worked) and, on a second line, the branch, the cost so far (`~$<cost>`, once the thread has used a token; its title gives the tokens), which holds its descendants' cost too, since a child has no row of its own, memory, which holds its running descendants' too, clean-up mark and goal; while any of its descendants work, a third line says how many (`1 child working`, `2 children working`) beside a turning icon, in the working colour, and the row keeps its own state, time and place in the list; a settled row has Wake and Delete there, and a waiting row shows its question with the answer buttons. A subagent's approval makes the row wait too, also after the turn that started the subagent ended; once it is answered the row works until the last subagent ends. The row of the open thread is marked selected. A row has no close button: a click on the open row's title closes the thread and shows the project's Home. Every click toggles, however fast, so a double-click opens the thread and closes it again. Pointing at a row for 600 ms shows the thread's hover card beside the sidebar: the machine with a table of Cost, Tokens and Memory under it, then the model, branch, PR and issue.

Sleeping threads are in a collapsible Sleeping section under the other rows, at the bottom of the sidebar when the list is short. Its header shows the count. It starts open, and each project saves its own open or closed state in `orchestrator.sidebar.sleepingOpen.<project name>` in local storage. It shows 10 rows, then a "Show N more" button that adds 25. A search opens it and shows every sleeping thread that matches; a sleeping thread with a waiting child stays in the top list.

An orchestrator's row has a small violet orchestrator icon before its pin icon, whose tooltip is `Orchestrator`, and the top bar shows the violet `Orchestrator` badge after its title, with no tooltip. Pinned threads show first, in the owner's order, with a pin icon in the row's top line that turns into an unpin icon on hover. A pinned thread that sleeps shows with the sleeping ones and keeps its pin. The owner pins from the row's menu (*Pin thread*, *Unpin thread*), with ⌘⇧P for the open thread, or by dragging a row into, inside or out of the pinned rows; the `Pinned` and `Active` labels show only during a drag, each with a 1px line after its text that turns accent on the label the drop goes to, and a 2px accent line marks the gap a drop goes into. Outside a drag a 1px line separates the pinned rows from the other live rows, only while both show (a search counts). Every unpin shows an `Unpinned` toast with Undo, which puts the pin back at its old place. Pinning a sleeping thread wakes it. The pins are in `~/.local/share/orchestrator/<key>/pins.json`.

## How a user reaches it

It is always on screen in the left sidebar. Click anywhere on a row to open the thread, click it again to close it, and right-click a row for its menu. A click on a row's own buttons (Wake, Delete, an answer) does only that button's action.

## How to drive it

The rows are front-end only, so the mock (`npx vite` in `desktop/frontend`) shows them with seeded threads, the first one open. Drive it with a private copy of `scripts/cdp.mjs`; hover needs a step that sends `Input.dispatchMouseEvent` of type `mouseMoved`, which the script does not have. Find the rows with `.thread-row` (`data-selected` marks the open one) and their titles with `.thread-open`. The Sleeping header is the sidebar's `.section-head`; the next element is its `.fold`.

The real app shows the pin rules the mock does not: the owner's Sleep unpins, a pin wakes a sleeping thread, and `PinThread` refuses an order the front end does not make. Drive a drag with `eval`: make a `DataTransfer`, then dispatch `dragstart` on the source row's wrapper, `dragover` on the target half of a pinned row or on a label, then `drop` and `dragend`, each a `DragEvent` with that `dataTransfer` and real `clientY` values from the target's `getBoundingClientRect()`.

## What goes wrong

- A subagent's approval after the turn needs the real app: ask a Supervised thread on Haiku to start one subagent in the background that runs `touch made.txt` and then `sleep 20`, and to end its turn at once. The row must go from working to waiting with Allow and Deny, back to working at the answer, and to idle at the end; the chat's card alone does not prove the row.
- A click on the open row's title closes it, so a click meant to hover or focus the selected row leaves the thread.
- The title's button covers the card with its `::after`, but the cost and memory (for their tooltips), the clean-up mark and, on a settled row, the dimmed text sit above it; the row's own click handler takes those clicks. A check by `elementFromPoint` alone finds a span there, not the button.
- Every mock thread has tokens, so the mock never shows a row or a card without a cost.
- The mock's cost is a fixed number, so only the real app shows a child's cost added to its parent's: start a Supervised thread on Haiku that delegates one child, then compare the parent's row with the `usage` events of both threads in the event log. A thread asleep at the app's start must keep its cost after a restart. The same thread shows a child's memory added to its parent's: the memory sample runs every 10 s, so read the rows (`projects.Service/Snapshot`) after one, and put the child to sleep to see the parent's figure fall back to its own.
- The mock has fewer than 10 sleeping threads, so "Show N more" never shows there; lower `SLEEPING_FIRST` in `ThreadSidebar.tsx` for the check and put it back.
- A closed section keeps its rows in the DOM, inert under a 0-height `.fold`: read `aria-expanded` and the fold's height, not the rows.
- The mock puts "#437 coupon strip" to sleep a few seconds after each load, so the count changes by one.
- The drop labels are not buttons: under the pointer they must show no hover background.
- A drag onto a thread's own gap changes nothing and must send no `PinThread`.
- The mock starts with no pin, and ⌘⇧P sent by agent-browser does not always pin; pin from the row's menu (a `contextmenu` event on `.thread-row`). The separator is the sidebar's `[role=separator]`: one with pinned and active rows, none during a drag or when a group is empty.
- The time and the working timer share the place at the row's right end: a change there must keep both visible on hover, on focus and under the list's keyboard cursor.
- The Sleeping header is sticky with a z-index, so in WebKit it can cover the list's overlay scroll bar; the list's `isolate` keeps the bar on top. Chrome, and so `scripts/cdp.mjs`, does not show this: check it in a WKWebView with overlay scroll bars, a list scrolled so the header sticks and the thumb near the top.
