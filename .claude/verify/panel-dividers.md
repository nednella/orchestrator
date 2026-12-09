# Panel dividers

## What exists

The hairlines between the sidebar and the chat, and between the chat and the docked right panel. A drag resizes the panel, a double click resets its width, and the arrow keys move it when the divider has the focus. The grip is wider than the line and reaches right only, so the scrollbar of the column on the left of the line stays free.

## How a user reaches it

Any thread with the sidebar open, and the right panel docked and open (*Show right panel*, ⌘⇧D) for the right divider.

## How to drive it

On the mock front end: `cd desktop/frontend && npx vite --port <port>`. The dividers are `.divider` (`role="separator"`). Drive real drags with `agent-browser mouse move/down/up`: on the chat scrollbar a few px left of the right divider, the chat's `.chat-scroll` `scrollTop` must change; a few px right of a divider, its `left` must move.

## What goes wrong

- A grip that reaches left covers the chat's scrollbar, so a drag there does nothing. `document.elementFromPoint` a few px left of each divider must give the column's own scroller, not `.divider`.
