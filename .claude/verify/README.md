# Verify map

Start the real app in a browser with the isolation env from `docs/testing.md`: `ORCHESTRATOR_HTTP=127.0.0.1:PORT` on a bare copy of `bin/orchestrator-dev.app/Contents/MacOS/orchestrator`. The app starts its services before it listens, so a page is not needed first; it prints the token the page needs in its address (`?k=<token>`) on stderr.

- [Terminal surface](terminal-surface.md): the terminal tabs of the right panel, a split of two or more, and the keys while a terminal has the focus.
- [Home composer](home-composer.md): the one composer on a project's Home, its Orchestrate, Thread and Note modes, chips, issue picker and send button.
- [Thread chat](thread-chat.md): a thread's chat in the centre, its scroll follow, the "Jump to latest" pill and the kept position.
- [Thread delete](thread-delete.md): Delete from a thread's menu, its confirm with the asleep children and the worktree box, and the refusal that shows in place of the confirm while a child runs.
- [PR updates](pr-updates.md): the one built-in message a thread gets when its PR has new comments, failing checks or a conflict, and the removal of the old PR command keys from a config.
- [Files view](files-view.md): the right panel's file tree and the open file, as source or as rendered markdown, and the scrollbar under its code.
- [Issue list](issue-list.md): the right panel's Issues view, its rows and the section's actions on the right of a row's title line on hover.
- [Pull requests panel](pull-requests-panel.md): the right panel's list of the project's open PRs, whose rows open GitHub, and the context card's PR row.
- [Context card Lineage](context-card-lineage.md): the Lineage rows of a thread's context card, and each child's step line, PR chip and changes chip.
- [Thread composer](thread-composer.md): a thread's composer: send, queue and Send now, Stop and Esc, drafts from orchestrator, the model chip and the settled thread.
- [Model menu](model-menu.md): the agents' tabs, the search and the keys, the levels and Default, and the change of a thread's model or agent.
- [Agent prompts](agent-prompts.md): the texts in `internal/prompts` that go into a thread's system prompt and the orchestrator tools' descriptions, and how to read what a thread really gets.
- [Thread list](thread-list.md): the thread rows of the left sidebar, the open row and how a click on its title closes it, and the hover card.
- [Sidebar bottom bar](sidebar-bottom-bar.md): the icon buttons under the thread list (Settings, Pull requests, Issues, Usage, News), the News dot for unseen items, and the More menu when they do not fit.
- [Project rail](project-rail.md): the project tiles at the left edge, their waiting and working lights, also on the current project, and the switch on a click.
- [GitHub connection](github-connection.md): the message and the top bar icon while the app has no GitHub token, Retry, and what a thread's gh and git may do.
- [Claude sign-in](claude-sign-in.md): `/login` and `/logout` in a thread's composer, the Sign in to Claude window, the Sign in notice under a signed-out reply and the note under a command Claude runs only in its terminal.
- [Panel dividers](panel-dividers.md): the hairlines that resize the sidebar and the right panel, and their grip, which leaves the chat's scrollbar free.
- [Thread browser](thread-browser.md): a thread's window in the project's Chrome for Testing, which the `browser` tool opens, and which a child keeps when the app puts it to sleep after its result.
- [Usage window](usage-window.md): the plan limits of each agent, their groups and failures, and today's tokens and cost.
- [Antigravity threads](antigravity.md): threads on Google's `agy`, how to start one from Home, what to check and what agy never asks for.
- [Codex threads](codex.md): threads on OpenAI's `codex`, how to start one from Home, what to check, what its sandbox asks for and what it cannot do yet.
