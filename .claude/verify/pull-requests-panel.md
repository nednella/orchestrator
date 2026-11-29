# Pull requests panel

## What exists

The right panel's Pull requests view lists the project's open PRs under a bar with search, sort, filters and saved views. Each row shows the PR's number, title, branch and the thread that works on it, or `no thread`. A click on a row opens the PR on GitHub; there is no detail view in the app. When the row's thread has the PR, the click goes through `openPR`, which also clears that thread's PR alert. The open thread's own PR is a row like the others. The PR row of a thread's context card opens the PR on GitHub too, not this view.

## How a user reaches it

The right panel's Pull requests row (letter P), or the pull request button at the bottom of the sidebar. The context card opens from the top bar's details button (⌘⇧B).

## How to drive it

Real PRs need a real GitHub repository, so drive the view on the mock front end: `cd desktop/frontend && npx vite --port <port>`, which runs on `mock.ts`. Its storefront project has threads with PRs and PRs with no thread. Replace `window.open` with a function that records its URL before you click, since the mock's `OpenURL` calls it. The rows are the buttons in `section[aria-label=Open]`.

## What goes wrong

- The search is stored per project (`pulls.prefs`), so a search from an earlier check still hides the rows when the view opens again. Clear it with the search's clear button.
- A thread whose `pr` is not set yet while the list already names it opens the URL from the list.
