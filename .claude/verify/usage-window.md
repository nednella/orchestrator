# Usage window

**What exists.** A window with a part for each agent on PATH: the limits of its plan, with what is left and when each starts again, and below them today's tokens and cost. Antigravity's limits stand under *Gemini models* and *Other models*. Codex's windows have the name of the time they cover, as *30 days*. An agent that is not on PATH does not show, and one that answers with no limits says "Codex gave no plan limits."

**How to reach it.** The Usage button in the sidebar's bottom bar, or the *Usage* action.

**How to drive it.** Run the app in a browser and open the window with no thread running: each agent is asked once. Compare Antigravity's values with `agy usage --json`, which uses no quota. On the mock page, `?agy=none` and `?codex=none` leave an agent out, `?limits=failed` shows a failed ask with the last values kept and `?limits=bare` answers with no limits. Look at it in light and dark, and at a window height of 945 px, where the body scrolls.

**What goes wrong.** Antigravity's values, and Claude's while no thread on Claude runs, are not asked for again until they are over 5 minutes old, so a second open shows the same ones. With a live thread on Claude or Codex each open asks that thread at once. Tokens of a model with no list price are in the total and not in the cost, and the line says how many.
