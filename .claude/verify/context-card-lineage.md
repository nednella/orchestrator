# Context card Lineage

## What exists

The Lineage section of a thread's context card lists the thread's parent, its delegated children, its forks and its subagents. A child row shows the child's title, its state and a state dot on its icon, and a click selects the child. While the child works, a muted line under the title shows its current step. Under that, a line of chips: a PR chip (PR icon in the PR's state colour, `#n`, the checks mark, an external-link icon) that opens the PR on GitHub, and a changes chip `+added −removed` for a child with a worktree of its own. A child with none of these stays one line. Parent, fork and subagent rows are one line. The children that do not sleep come first, and among them the ones that wait on the owner, each group in start order. A waiting child's second line is its question (from its approval: a tool approval as `Bash: npm install`, a question or a plan by its first line; with no approval, its last reply), cut at two lines, and a click on it scrolls this thread's chat to the child's question (the `<child> asks` row) and keeps this thread selected; a waiting child with no approval opens on a click. The heading counts them: `Lineage · 1 waiting · 1 running`, each part only when it is not zero; subagents count as running only. The running subagents come after the children that do not sleep. The sleeping children and the subagents that ended (`Done`, `Failed`, `Stopped`) fold into one `N finished` row under them, N being both together, closed at first; a click opens it and shows the sleeping children, then the ended subagents, and its `aria-expanded` says which. A click on a subagent in the fold opens it, as one outside does. The forks come last.

A right-click on a child row, also one inside the fold, opens the child's menu: Open, Show in chat, Stop while it works, Wake while it sleeps, Sleep, Delete with its confirm. Show in chat scrolls this thread's chat to the child's latest card (its result card, else the card its delegation made) and marks it with an accent outline that fades in 1.8 s; while it is marked, its row's wrapper in the chat has `data-marked`. The menu of a child's card in the chat has no Show in chat.

## How a user reaches it

Select a thread that has children, then open the context card from the top bar's details button (⌘⇧B).

## How to drive it

Drive it on the mock front end: `cd desktop/frontend && npx vite --port <port>`. In the storefront project, "checkout tests scratch" has a working child with a worktree and a PR ("Retry the flaky checkout test"), a working child in its folder and an idle one with a result card. Open the page with `?childask=question` to make "Find the flaky checkout test" wait on a question (`?childask=tool` for a tool approval, `?childask=plan` for a plan). Scroll the chat to the top before a click on the waiting row, so the jump shows. To check a jump from a subagent's view, open the page without `childask`, send `agents` to "checkout tests scratch", open a subagent from its chat, then use Show in chat: the chat comes back in its place. "#430 thumbnail ratio" has two sleeping children, one with a worktree and one in its folder, and two subagents that ended, so its fold reads `4 finished`. After `agents` to "checkout tests scratch", its two subagents show as `Running` above the fold and move into it as each ends. Open the page with `?lineage` to give "#454 product page split" a child and a fork. Replace `window.open` with a function that records its URL before you click the PR chip, since the mock's `OpenURL` calls it.

## What goes wrong

- The card can stay closed after a new thread is selected; ⌘⇧B toggles it, so a second press closes it.
- A click on a chip must not select the child: the top bar must still name the parent after it.
- A changes chip counts from the nearest point the branch left: `origin/<default>`, the parent's branch or the commit the child's worktree started at. A child rebased onto a newer default branch, or onto new commits of its parent, must show only its own lines. The mock cannot show this; check it in the real app with a Lead thread that delegates two `worktree` children, commits made by hand in their worktrees, and `threads.Service/Changes` over the HTTP shim.
- A child in its parent's folder must show no changes chip, since its read would give the parent's numbers.
- The fold's rows mount only while it is open, so a closed fold has no child or subagent rows in the DOM.
- A sleeping child has no step line and keeps its PR chip. It keeps its changes chip only while its worktree is on disk.
- In the popover card (a window too narrow for the card over the chat), the child menu renders outside the card: a click in it must still run the item, and Esc must close the menu first and the card only at a second Esc. Show in chat and a click on a waiting row close the popover.
- A chat that mounts as the jump is asked, as after a subagent's view, must end at the card, not at its end. React's StrictMode runs the chat's mount effects twice in development, so check this on the mock.
