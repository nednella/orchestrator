# Model menu

**What exists.** The chip at the right of a composer's footer shows the agent's mark, the model, the level and the access, and opens the menu: a rail with Favorites and a tab for each agent, the list of models with a search, the Reasoning column, and a footer with the speed, Ultracode and the access. On Home it lists every agent that is installed. A running thread's menu has its own agent alone, with the model fixed and the level to change. A search covers all the agents the menu has, whatever the tab, with the favorites first.

**How to reach it.** Click the chip on Home or in a thread's composer. Up and Down move in the list, Enter picks, Right picks and goes to the levels, Left goes to the rail or back, and ⌘1 to ⌘9 pick the first nine rows.

**How to drive it.** `npx vite` in `desktop/frontend` serves it on the mock, which has both agents: `?agy=fails` is an Antigravity that does not give its models, `?agy=none` a Mac without it, and the thread "Where do we set the cache headers?" runs on it. The chip is `[aria-label^="Model, effort"]`, a tab `[data-model-rail] [aria-label=Antigravity]`, a row `[role=option]` with the id `model-option-<id>` and a level `[data-effort-level]`. With the real `agy`, pick a model and leave the level at Default: the row shows the level the session runs at once it is open.

**What goes wrong.** The front end keeps the last list in `localStorage` (`orchestrator.agents`), so clear it before a check of a list that fails or is empty. A click on the open thread's row goes to Home, whose chip looks the same. Antigravity's Orchestrator models have no levels: the column says so, and nothing is checked in it.
