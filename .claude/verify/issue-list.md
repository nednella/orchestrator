# Issue list

## What exists

The right panel's Issues view lists the project's open issues in their queue sections. Each row shows the issue's number and title on one line, and under it the type, the model and effort labels and the issue's thread, when it has any of them. A row with no thread shows its section's actions (the first two as buttons, the rest in ⋯) on the right of the title line, only while the row is hovered, holds the focus or has its ⋯ menu open; on a touch screen they always show. The title truncates to make room for them, so the row keeps its height on hover. A row with a thread shows its PR mark there instead and no actions. A click on the row opens the issue in the reader.

## How a user reaches it

The right panel's Issues row (letter I), or the Issues button at the bottom of the sidebar.

## How to drive it

Real issues need a real GitHub repository, so drive the view on the mock front end: `cd desktop/frontend && npx vite --port <port>`, which runs on `mock.ts` and `mockIssues.ts`. The rows are `.issue-row[data-issue=<n>]`; the actions are in its `.issue-actions`. Hover a row with `agent-browser hover` and compare its `getBoundingClientRect().height` with the height before. To check a narrow panel, set a smaller width on the rows' parent.

## What goes wrong

- The actions show through CSS (`.issue-actions` in `index.css`), not React state, so a check of the DOM alone finds them on every row; read their computed `display`.
- A row with only a title is the one where a change in height on hover shows most.
