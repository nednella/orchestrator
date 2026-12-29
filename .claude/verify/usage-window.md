# Usage window

**What exists.** A large window with a part for each agent on PATH and a card for each limit of its plan: what is left, a bar, and when it starts again. The line on a bar is where an even pace would be, the hatch is what the reset gives back, and the icon beside "left" says whether the use is ahead of that pace, on it or under it. A bar under the pointer, or with the keyboard's focus, shows a card with the exact reset time. Antigravity's labels name the models, as *Session · Gemini models*. Codex's windows have the name of the time they cover, as *30 days*. Notices stand under the limits: an ask that failed, with the cause as its tooltip, and "Codex gave no plan limits." for an agent that answers with none. The header has today's tokens and cost. An agent that is not on PATH does not show.

**How to reach it.** The Usage button in the sidebar's bottom bar, or the *Usage* action.

**How to drive it.** Run the app in a browser and open the window with no thread running: each agent is asked once. Compare Antigravity's values with `agy usage --json`, which uses no quota. On the mock page, `?agy=none` and `?codex=none` leave an agent out, `?limits=failed` shows a failed ask with the last values kept and `?limits=bare` answers with no limits. Look at it in light and dark, at a window height of 945 px, where the body scrolls, and at a width of 700 px, where the bars stand under the figures.

**What goes wrong.** Antigravity's values, and Claude's while no thread on Claude runs, are not asked for again until they are over 5 minutes old, so a second open shows the same ones. With a live thread on Claude or Codex each open asks that thread at once. Tokens of a model with no list price are in the total and not in the cost, and the line says how many.
