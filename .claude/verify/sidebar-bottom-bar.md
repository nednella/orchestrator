# Sidebar bottom bar

## What exists

A row of icon buttons under the thread list: Settings, Pull requests, Issues, Usage and News, then the update button at the right. Pull requests, Issues and News open their view as a tab of the right panel, and a second click closes the panel; Usage opens its modal; each shows as pressed while its view or modal is open. The News button has an accent dot while the digest has items the owner has not seen, and its label then says how many (`News, 7 new`). Buttons that do not fit go into a More menu, the last ones first, with the same labels. The right panel's list has no News row and no key for it.

## How a user reaches it

It is always at the bottom of the sidebar while the sidebar is open, on Home and in a thread.

## How to drive it

The real app in a browser (see `docs/testing.md`). The buttons are `button[aria-label]` with the labels above; `aria-pressed` says which is open. A new project has no digest items, so its News shows no dot. `npx vite` serves the front end on `mock.ts`, whose digest has seven unseen items (`?digest=empty` for none). To see the More menu, narrow the bar: set a `width` of about 200px on the bar's element.

## What goes wrong

- Opening News marks its items seen, so the dot goes at the first open; check the dot before any open, or in a fresh profile.
- A News tab that is open stays open after a reload, and the button then shows as pressed.
- A real app on a fresh state folder may start the weekly digest run with `claude` soon after it starts; stop the app when the checks end.
