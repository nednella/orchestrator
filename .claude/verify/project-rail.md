# Project rail

## What exists

The column of project tiles at the left edge of the window, then the Add project button. Each tile shows two letters of its project's name on the project's colour; the current project's tile is fully lit, and the others are dimmed: a faint fill and faint letters, brighter on hover. The lights on dimmed tiles stay at full colour. A tile has a light in its top-right corner, in a notch cut from its fill: red and pulsing while a thread of the project waits on the owner, else green while one works, and none otherwise. A child counts in its top-level thread's project. The current project's tile shows its light too. Hovering a tile shows the project card with its counts; a right-click opens the project's menu.

## How a user reaches it

It is always on screen, on Home and in a thread. A click on a tile switches to that project: the tile shows as current from the click, its fill at full strength at once, and the thread list follows once the app has switched. A failed switch puts the mark back on the current tile.

## How to drive it

The real app in a browser (see `docs/testing.md`), or `npx vite` on `mock.ts`, whose storefront and orchestrator projects have waiting threads, docs has one working and scratch and api have none. The tiles are `nav[aria-label=Projects] .project-tile`; `data-selected` marks the current one and `data-light` holds `waiting` or `working`. Each tile's `aria-label` names the counts.

## What goes wrong

- The light is a separate span over a masked fill: a tile with `data-light` but no visible dot, or a dot with no notch, means the two are out of step.
- The current tile has a box shadow; check the light still sits clear of it.
- The mock switches at once, so the moment between the click and the switch cannot be seen there without a delay added to its `SwitchProject`.
