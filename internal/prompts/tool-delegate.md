<!-- placeholders: none -->

Start a child thread that works on a task of its own, and return its thread id at once. The child runs in the background: you do not wait for it. When it finishes, its result comes to you as a message, so you need not poll. Use `wait` only when you cannot go on without the result.

Fields: `task` is what the child must do; write it so the child needs nothing else, since it does not see your conversation. `title` names the thread. `access` is `read`, `supervised` or `full`; the child never gets more than your own access, and by default gets yours. `model` and `effort` pick the child's model and effort, and the model picks its agent; without `model` the child gets the owner's default model, not yours. `project` is a project's name or key; by default the child works in yours. In another project, `folder` is its folder and `worktree` starts from its default branch. `where` is `folder` (the project folder, the default for a read child), `worktree` (a new worktree on a new branch, the default for the others) or `issue` (the worktree of an issue, which `issue` must name).

A `worktree` or `issue` child owns its branch and its pull request: the app sends it that pull request's updates (new comments, failing checks and conflicts), and wakes it for them when it sleeps, and the reply of each such turn comes to you as a later result. So to split your work into several pull requests, delegate one such child for each, and never push their branches yourself. A `worktree` child starts from your folder's commit, so a pull request of its own against the default branch also carries your commits that are not merged yet: say in `task` which branch its pull request goes against.

A thread has a limit on how deep children go and on how many run at once; past it, this tool fails with the reason.

Delegate a part of the work that can run without your context, or beside your own part, and go on with your own part.
