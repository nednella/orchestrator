# Home composer

## What exists

One composer at the bottom of a project's Home: a rounded box with the text, and a footer with the mode switch **Orchestrate · Thread · Note** at the left and a round send button at the right. In Thread mode the footer also has the access chip (Read or Write, the access the new thread starts with), the model and effort chip, and `#`, which opens the issue picker in a drawer attached above the box. A picked issue shows as a chip above the text; an issue that already has a thread shows a line above the box, and the send button says "Open thread". In Orchestrate mode the send button says "Start orchestrator" and the text starts an orchestrator: a Read thread, pinned at the top of the pinned threads, whose sidebar row and top bar show an orchestrator badge. The model chip works as in Thread mode, and its access picks what the orchestrator's children may get, Supervised or Full; Read is not offered, and a Read access on Home starts it as Supervised. There is no `#` and no issue picker. In Note mode the send button says "Add note" and the text is filed as a note. In every mode the paperclip after the mode switch, a paste or a drop attaches images, which show above the text and go with the note or with the new thread's or orchestrator's first message, also with an issue picked. Each project keeps its own draft and mode, also when the user leaves Home and comes back, and its attached images too while the app runs: a reload drops them.

## How a user reaches it

⌘N opens Home in Thread mode with Read, ⌘M with Write; the mode switch's Note puts it in Note mode. Esc on Home puts the focus in the composer. Typing `#` starts the issue picker; Up and Down move in it, Enter or Tab picks, Esc closes it.

## How to drive it

`npx vite` in `desktop/frontend` serves the front end on `mock.ts`, which has issues, notes and threads. The text is `textarea[aria-label="New thread"]` (or `"New note"`, `"New orchestrator"`), the mode switch `[aria-label="Composer mode"]`, the chips `[aria-label^="Access"]` and `[aria-label^="Model"]`, the picker `[aria-label="Pick an issue"]` and its list `[role="listbox"][aria-label="Issues"]`. The editor is `[role=textbox][aria-label="New thread"]` (the sidebar's New thread button has the same label). A paste of an image can be sent as a `ClipboardEvent` with a `DataTransfer` that holds a `File`.

## What goes wrong

- Enter with nothing to send must do nothing; with an issue picked and no text it starts the issue.
- A chip menu must close on Esc without the composer losing the focus.
- Wait out the start-up splash (about 6 s) before the first key, or the key is lost.
- In Orchestrate mode, typing `#` must not open the issue picker, and a picked issue from Thread mode must not go with the orchestrator.
- Check all three themes: the box fill, outline and segment colours are tokens of their own.
