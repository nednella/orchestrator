# Claude sign-in

## What exists

A thread's Claude runs headless and refuses `/login` and `/logout` ("/login isn't available in this environment."), so the app does them. `/login` and `/logout` are in a thread's slash menu beside `/fast`, and sending either alone runs the app's own action; neither reaches Claude. `/login` opens the Sign in to Claude window: the app runs `claude auth login --claudeai`, which opens the default browser and usually finishes by itself, and the window shows an "Open the sign-in page" link and a field for the code the page shows when it does not. Done shows who is signed in; a failure shows Claude's own error (from its stderr) and Try again; Cancel or Esc stops the CLI. A second `/login`, as after a reload, stops the first CLI and starts a new one. `/logout` asks "Sign out of Claude?" first. A reply Claude sends signed out ("Not logged in · Please run /login", marked `apiError: authentication_failed` in the chat log) shows "Claude is signed out, so this thread cannot run." with a Sign in button. A reply that refuses any other terminal-only command (`/status`, `/resume`, …) gets a small note to run it in `claude` in a terminal.

## How a user reaches it

Type `/` in a thread's composer and pick `/login` or `/logout`, then Enter. The Sign in button is under a signed-out reply in the chat.

## How to drive it

Run the real app in a browser as the README says, with `CLAUDE_CONFIG_DIR` set to an empty throwaway folder: Claude is then signed out, `auth.Service/Status` says `loggedIn: false`, and a new thread's first turn gives the signed-out reply. Send `/status` to get the refusal note. Put a folder with a fake `open` script first on the app's PATH, or each sign-in opens a page in the owner's real browser. A wrong code typed in the window makes the real CLI fail with "Couldn't log in: That code wasn't accepted…". In the mock (`npx vite`), `/login` waits 600 ms for the link and finishes after 6 s or at once on any code.

## What goes wrong

- Never confirm Sign out, and never finish a sign-in, against the owner's own Claude config: both change the login every thread uses.
- The cdp page closes when its script ends, which leaves the CLI running; the next `/login` replaces it, and Cancel or the app's quit stops it.
- A click on the open thread's title closes it, and the cdp profile keeps the open thread over runs: check `.thread-row[data-selected]` before clicking.
- Whether a running thread picks up a new sign-in without a restart needs a real sign-in, so only the owner can check it.
