# Context card Lineage

## What exists

The Lineage section of a thread's context card lists the thread's parent, its delegated children, its forks and its subagents. A child row shows the child's title, its state and a state dot on its icon, and a click selects the child. While the child works, a muted line under the title shows its current step. Under that, a line of chips: a PR chip (PR icon in the PR's state colour, `#n`, the checks mark, an external-link icon) that opens the PR on GitHub, and a changes chip `+added −removed` for a child with a worktree of its own. A child with none of these stays one line. Parent, fork and subagent rows are one line. The running children come first. The sleeping ones fold into one `N sleeping` row under them, closed at first; a click opens it and shows their rows, and its `aria-expanded` says which.

## How a user reaches it

Select a thread that has children, then open the context card from the top bar's details button (⌘⇧B).

## How to drive it

Drive it on the mock front end: `cd desktop/frontend && npx vite --port <port>`. In the storefront project, "checkout tests scratch" has a working child with a worktree and a PR ("Retry the flaky checkout test"), a working child in its folder and an idle one. "#430 thumbnail ratio" has two sleeping children, one with a worktree and one in its folder. Open the page with `?lineage` to give "#454 product page split" a child and a fork. Replace `window.open` with a function that records its URL before you click the PR chip, since the mock's `OpenURL` calls it.

## What goes wrong

- The card can stay closed after a new thread is selected; ⌘⇧B toggles it, so a second press closes it.
- A click on a chip must not select the child: the top bar must still name the parent after it.
- A child in its parent's folder must show no changes chip, since its read would give the parent's numbers.
- The fold's rows mount only while it is open, so a closed fold has no child rows in the DOM.
- A sleeping child has no step line and keeps its PR chip. It keeps its changes chip only while its worktree is on disk.
