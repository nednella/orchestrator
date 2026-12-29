# Config

## Config file

`~/.config/orchestrator/config.yaml` (`ORCHESTRATOR_CONFIG` overrides the path). The app writes it when projects are added or removed, when a setting changes and when a project is set up, and keeps every key below, its comments and its `~` paths. It checks the file every 2 seconds and takes in a hand edit while it runs; a file that does not load shows a warning and leaves the config as it was, and the app does not save over it until it loads again. Before each save the app reads the file again, so a setting changed in the app keeps a hand edit. `data_dir` still takes effect only when the app starts.

```yaml
data_dir: ~/Library/Mobile Documents/com~apple~CloudDocs/orchestrator   # optional; default ~/.local/share/orchestrator. The settings panel writes it; the app reads it when it starts
projects_dir: ~/code           # the folder a new project is made in, and where the folder browser of Add project starts; default ~/code (the browser starts in ~/ while unset). The settings panel writes it
keep_mac_awake: true           # stop the Mac idle-sleeping while a thread works. The settings panel writes it
app_theme: dark                # light or dark; unset follows the macOS appearance. The settings panel writes it
app_theme_dark: black          # the theme the dark appearance shows: black (the default), midnight, umber, linen-dark or upscope-dark; a saved violet, a theme the app no longer has, shows black. The settings panel writes it
app_theme_light: light         # the theme the light appearance shows: light (the default), linen, midnight-light, umber-light or upscope-light. The settings panel writes it
app_accent_dark: "#f47db9"     # the accent the dark appearance shows, a color written #rrggbb in quotes (a bare # starts a YAML comment); unset is the theme's own. The settings panel writes it
app_accent_light: "#be222a"    # the accent the light appearance shows, as app_accent_dark; unset is the theme's own. The settings panel writes it
app_text_scale: 1.2            # text size as a multiple of the default, 0.48 to 2.08; unset is 1. The settings panel writes it
editor_app: Visual Studio Code # the macOS app that "Open in VS Code" opens a thread's folder with, through open -a; unset is Visual Studio Code
new_thread_place: worktree     # where a thread with no issue starts, at every access: worktree (a new worktree, the default) or project (the project folder, on the branch checked out there); see Where a thread runs. The settings panel writes it
new_thread_access: supervised  # the access the composer starts a new thread with: read, supervised (the default) or full; a thread can change it in the model menu. The settings panel writes it
projects:
  - name: storefront
    directory: /Users/me/code/storefront
    color: teal                # the colour of the project's tile: teal, cyan, sky, blue, indigo, violet, purple, magenta, steel or silver, or a hue in whole degrees from 0 to 359 (such as 145) for a colour of your own at the same brightness. Unset, or a value the app does not know, counts as unset: the app then picks one no other project uses (any one when all 10 are used) and writes it here, so it never changes by itself. It does so when it starts, when it reads a hand edit and when a project is added, and never for a project whose folder is not on this Mac. *Colour* in the project's right-click menu on the rail writes it: a colour, a hue on its Custom strip, or Random
    # everything below is optional; the values shown are the defaults
    queue_sections: []         # the groups of the queue, in order; see below
    setup_command: ""       # shell command that sets up a new worktree, run in a terminal in it while the agent already works; {branch}, {worktree}, {dir}, {base}; "" runs nothing
    cleanup_mode:              # does the app clean up by itself? Either way a merge or close of the PR of a thread's branch puts the thread to sleep, and a clean-up keeps the thread, asleep, and its branch. The settings panel writes it
      merge: auto              # auto or manual: after the pull request merged, also while the app was closed
      close: manual            # auto or manual: after the pull request closed unmerged, also while the app was closed
    browser_enabled: true      # give threads the browser tools, and tell them about the browser. The settings panel writes it
    digest_schedule: weekly    # weekly or off. The settings panel writes it
    pr_poll_interval: 10s      # how often to poll the pull requests; at least 1s
```

*Add project* in the project rail makes a new project or opens a folder. *New project* makes `<projects_dir>/<name>` from the typed name (lower case letters and digits, other runs turned into one `-`; `-2`, `-3` and so on when the folder is there), runs `git init` on the branch of git's `init.defaultBranch` (`main` when unset), writes a `README.md` with the name and commits it as `Initial commit`. A commit that fails, for example without a git user, still adds the project and warns. With *Create private repository on GitHub* ticked (shown while `gh` is signed in) it then runs `gh repo create <folder> --private --source .` and `git push` in the background.

*Forget project*, last in a project's right-click menu on the rail and shown while the rail has another project, asks first, then deletes every thread of the project as Delete does without the worktree, closes its terminals and removes its entry, with every key of it, from the config. Its worktrees, branches, notes, events and digest stay on disk, and *Add project* on the folder later adds it as a new project.

`editor_app` is the app the thread menu's, the palette's and the thread details card's *Open in VS Code* opens a thread's folder with: `open -a <editor_app> <folder>`, run without a shell. The card names the app: *Open in Zed* for `editor_app: Zed`. The folder is the thread's own worktree when it has one, else the project folder; a thread whose worktree is gone opens nothing and says so.

`setup_command` is the set-up of a new worktree, such as installing the dependencies. Orchestrator makes the worktree itself, with `git worktree add -b <branch> <folder> <base>`, and then runs the command through `sh -c` in a terminal of the project that starts in the new worktree: the thread's agent starts at once and does not wait for it, and the terminal shows in the thread's terminals while it runs. `{branch}` (the issue's branch, `issue-<n>`; `thread-<token>` for an owner's thread with no issue; or, for a child, one named from its title), `{worktree}` (the worktree, `<project>/trees/<branch>`), `{dir}` (the project folder) and `{base}` (`origin/<default branch>`, or the local default branch when origin has none) are shell-quoted. While the command runs the thread's chat shows "Running the set-up command"; the line goes when it exits with 0, and the terminal closes. A command that exits with another code leaves its terminal open as a shell and keeps a line with the exit code and a button that opens it; the thread goes on. It runs for each worktree orchestrator makes, also for an existing issue branch and for the worktree a wake puts back after a clean-up, and never for a worktree that was there before or at a wake that finds the worktree still there. A delete or a clean-up of the thread stops it first. When a start fails or is cancelled, a retry runs it again unless it ended with 0 or its terminal still runs it; a failed start keeps its worktree for that retry, and a cancelled one removes it when the checks of a clean-up pass. A project that used `setup_command` to make the worktree itself must now leave that to orchestrator: a command that runs `git worktree add` fails, since the worktree is there.

A clean-up removes the worktree orchestrator made for the thread with `git worktree remove <worktree>`, run through `sh -c` in the project folder after the safety checks; the branch stays, unless a delete of the thread removes it: a delete takes a branch orchestrator cut for the thread once its worktree is gone, when it has no commit since the worktree's start and origin has no copy of it. There is no key for it. It adds `--force` only when you force a clean-up, so a worktree with changes goes only then. No clean-up, forced or not, and no delete removes a worktree that an end of a mutagen sync session on this Mac is or is inside, as `mutagen sync list` shows them: with that folder gone mutagen halts the session on a root deletion, which can empty the other end. A thread that only goes to sleep, a child too, keeps its worktree. Every clean-up, and the checks of a delete with the worktree, measures a worktree from the commit it started at (`baseOid` in `worktrees.json`, the parent's commit for a child): one with no commit since then has only its changes to lose, so origin is not fetched, and commits from before it, as a parent's unpushed work, do not keep it. It runs once per worktree, and only while the folder recorded in `worktrees.json` still holds the worktree orchestrator made for that thread: never on the project folder, git's main worktree, a worktree a human made (also one at a path orchestrator used before) or one a thread only ran in, forced or not. A thread with no worktree orchestrator made runs no command and loses only its temp folder and browser window. The worktree counts as removed once git no longer lists it and its folder is gone, whatever the command's exit code; a command that fails and leaves it blocks the clean-up with `the clean-up command failed: <first line of its error>`, and one that exits 0 and leaves it with `the clean-up command left <path>`.

A clean-up the checks kept after the PR of a sleeping thread's branch merged or closed is tried again, with every check, every hour, and at each start of the app when `cleanup_mode` cleans that PR up by itself (`auto`; under `manual` the ask comes back after a restart and stays an ask), so a worktree kept for a running turn, a shell or work not yet pushed goes once that has ended; a clean-up that asks you first is never tried by itself, nor is the clean-up of a thread you woke. *Clean up now* in a thread's right-click menu runs the clean-up at once, with every check: on every kept clean-up, whatever kept it, and on a thread whose worktree is still there while no clean-up runs or asks. *Clean up anyway* forces a kept one.

The text that the app types on its own, an issue action's `command`, the set-up thread's start and a pull request's news, starts with `APPLICATION_PROMPT: `, so the agent knows it is not from you. A slash command is typed as it is, since Claude Code runs one only at the start of the prompt. A thread gets this text as a message through its host, a pull request action's sentence too.

A pull request's news reaches the thread of its branch as one built-in message, `internal/prompts/pr-update.md`, with no key to set. One fetch that finds several events sends one message that lists them: new comments or reviews (not approvals, not the gh user's own, and not while the PR is a draft, when they count as seen), failing checks on a new commit with the names of the checks, and a conflict with the base branch. A thread in the middle of a turn gets it when the turn ends, and a settled issue thread is woken for it. The message tells the agent to fix only what failed and to leave the merge, the ready mark and the reviewers to you. A project's own rules for pull requests, such as how to bring in the base branch, belong in its `CLAUDE.md` or `AGENTS.md`.

### Queue sections and actions

`queue_sections` groups the queue and says which threads each group can start. Each section matches issues by label and lists actions.

```yaml
queue_sections:
  - name: Inbox
    labels: []                  # issues with no labels
    actions:
      - {name: Plan, command: "/plan {n}", model: opus, effort: high, access: read}
      - {name: Work, command: "/work {n}"}
  - name: Needs plan
    labels: [plan]
    draggable_from: [Inbox]     # only issues of these sections can be dropped here; unset takes any
    actions:
      - {name: Plan, command: "/plan {n}", model: opus, effort: high}
  - name: Ready
    labels: [ready]
    draggable_from: []          # takes no drops: only a thread adds "ready"
    actions:
      - {name: Work, command: "/work {n}"}
  - name: Review
    labels: [review]
    draggable: false            # its issues can not be dragged out; on unless false
    actions:
      - {name: Work, command: "/work {n}"}
  - name: Rest
    labels: ["*"]               # every issue the sections above did not take
    actions:
      - {name: Open, command: ""}
```

- An issue goes in the first section it matches: it has any of the section's `labels`, or the section's `labels` is empty and the issue has none, or the section's `labels` holds `"*"`, which matches every issue.
- So a `"*"` section placed last takes every issue the sections above it did not. A section after it would never be reached, so a config with one does not load.
- An issue no section matches goes under one folded row below the last section, `<n> more issues match no section`, with the `Start` action. A last `"*"` section is only needed to give those issues a name or other actions.
- In a command, `{n}` is the issue number, `{title}` its title and `{branch}` its branch, `issue-{n}`. The `Start` action always names the branch. An empty `command` starts the agent with nothing typed. `model` and `effort` are optional and name a model of any agent, as below, so `model: agy/gemini-4-neon` with `effort: high` runs the action on Antigravity and `model: codex/gpt-6-luna` on Codex. A config with a value claude would not take does not load. The models of agy and codex are known only while the app runs, so a config with a wrong one loads and the action refuses to start a new thread: `The action Work cannot start: agy/gemini-4-carbon takes an effort of low, medium, high, not "max"`.
- `access` is what the action's thread may do without asking: `read` (the agent plans, and changes nothing in the project that you did not allow), `supervised` (the default: commands and edits ask in the chat, unless the agent's own settings allow them) or `full` (every tool runs without asking). Every thread follows its branch and pull request, whatever its access. An issue has one thread: starting any action of an issue whose thread runs opens that thread, and one whose thread is asleep wakes it with its own access. The queue row links to it. A config whose action sets `kind` does not load; use `access: read`.
- A thread started by an action is titled `#<n> <title>`, with the action's name as a badge beside it.
- The first action of a section is its default. A section needs a name, an action needs a name, and each is unique in its list; a config that breaks this does not load.
- Dragging an issue to another section relabels it on GitHub: it loses the labels of the section it left and gains the first label of the section it enters. No thread starts. A section with no labels takes an issue only when no label is left.
- A move can be undone from the app; the app remembers the last move of each issue until it quits.
- `draggable: false` keeps the issues of a section from being dragged out. `draggable_from` lists the sections whose issues may be dropped in; each must be a section other than this one. Issues no section takes count as one section that can be dragged out, and `draggable_from` never lists it.
- A `"*"` section takes no drops, so it can not have `draggable_from`; a config that sets it does not load.
- With no `queue_sections` the queue is one list, and each issue has one action, `Start`, which types `Work on issue #<n>: <title>`. A section with no actions has that same action.

### How a thread picks its model

The agent gets a model and an effort, claude as `--model` and `--effort`, from the first of these that sets a value, model and effort each on their own:

1. the issue's `model:<x>` or `effort:<y>` label (a value the agent would not accept is ignored, and the queue row shows the label in red, with the reason when you point at it);
2. the action's `model` and `effort`;
3. the agent's own settings, read when the thread starts. For claude: `model`, and the effort in `modelSettings.<model>.effortLevel` for the model chosen (an alias such as `opus` takes the newest `claude-opus-…` entry), else `effortLevel`, from the project folder's `.claude/settings.local.json`, then its `.claude/settings.json`, then `settings.json` in `$CLAUDE_CONFIG_DIR` or `~/.claude`. agy has no default level for a model: a thread starts at the level of agy's own default model, or the nearest one its model takes. The app learns it only from the running thread, so the model menu says `Default` before the start and the row shows the level after it. codex starts a thread at the level its model has by default, whatever its own `config.toml` says.

The model picks the agent too: an id that starts with an agent's name and a `/`, as `<agent>/<model>`, is that agent's, and any other id is claude's. The agents are claude, `agy`, Google's Antigravity, and `codex`, OpenAI's Codex, so `agy/gemini-4-neon` is a model of Antigravity's and `codex/gpt-6-luna` one of Codex's; an id with any other prefix is refused, as a value the agent would not accept is. An effort is checked against the model picked for the thread: when the issue's label picks a model that does not take the action's `effort`, that effort is left out. A model with no levels takes no `effort` at all: `agy/gemini-pro-orchestrator has no levels of effort, so it does not take "high"`.

claude takes the aliases `default`, `best`, `fable`, `opus`, `sonnet`, `haiku` and `opusplan`, and any full id that starts with `claude-`, each with or without `[1m]`, at an effort of `low`, `medium`, `high`, `xhigh`, `max` or `ultracode`, which is `xhigh` with Claude's multi-agent workflow on. claude has no command that lists its models, so the aliases and the models the model menu offers are fixed in the app, and a full id is taken without a list.

agy takes the models `agy models` lists for your account, as `agy/<family>` with the family's levels as efforts: `gemini-4-neon-high` there is `model: agy/gemini-4-neon` with `effort: high`. The model menu lists them, and so does the error an agent gets for an unknown `model` in `delegate` or `new_thread`. Until agy has listed them, any well-formed model and effort pass, and a thread with a wrong one fails at its start with agy's reason.

codex takes the models its CLI offers your account, as `codex/<model>` with the model's own levels as efforts, under the same rules. The menu leaves out the models codex hides and the level `persistent`, at which one turn may go on for days.

A new thread, or one started from a note, has no action and no labels. A thread started from a note gets the note's text as its first message. When nothing sets a value, no flag is passed and the agent uses its own default.

The row shows that choice at first. A thread on Antigravity with no picked level shows the level its session runs at as soon as the session opens. From claude's first turn on, the row shows what claude used last: the model and effort on the newest line of its transcript, read at the end of each turn, so a `/model` change inside the thread shows. The state file keeps them, so a restart of the app shows them without a new turn. The usage events keep the model each turn ran on. You change a thread's model in the menu of its composer, also to a model of another agent: that agent then starts a new session, and its first message carries the thread's chat as text, at most the newest 100 KB. A slash command sent as that first message reaches the agent as plain text and does not run; the next one does.

### What a thread runs

Every thread runs its agent, `claude`, `agy` or `codex`, under `orchestrator host`, and the app follows the host's stream for the thread's state. The agent's command must be on PATH: without it a thread on that agent does not start, with an error such as "claude is not installed: install it or put it on PATH". While `claude`, the default agent, is missing, the app also shows a warning that names it. An app started from Finder gets a short PATH; when it lacks `tmux`, `gh`, `claude`, `agy` or `codex`, the app adds the folders on the login shell's PATH, then `/opt/homebrew/bin` and `~/.local/bin`.

A thread on Antigravity needs `agy` on PATH, 1.5.26 or newer, and signed in. Without that its start fails and says what to do: install agy, run `agy update`, or run `agy login` in a terminal; orchestrator never signs in for you. What differs from a thread on Claude:

- Its row shows its tokens and no cost, since agy gives none and your Google plan pays for its models. A sum with such tokens in it says that they have no known price. agy does not tell what its subagents use, nor a turn it starts itself, so those tokens are not counted.
- Fast mode is off.
- Edit from here does not put files back: agy cannot undo them, and the confirm says so.
- An agy older than 1.5.28 cannot fork from the middle of a chat, which Edit from here needs too, so the app refuses both and says why.
- The Usage window shows the limits of its plan beside Claude's, from `agy usage --json`, which uses no quota. The app asks when you open the window and the values are over 5 minutes old, and every 5 minutes while a thread on agy runs.
- A Supervised thread asks for every command, since agy has no list of commands to allow; only `gh issue create`, `gh issue comment`, `gh issue edit` and, for a thread with a browser, `agent-browser`, each as one plain command with no shell syntax, and orchestrator's own tools run unasked. A change of access needs no restart, also to and from Full.
- agy never asks for an edit in the thread's own temp folder (`TMPDIR`), so also a Read thread writes there.
- Stop also ends what agy runs in the background in that thread, a server among it.
- agy starts the MCP servers a repository names in `.agents/mcp_config.json` without asking.
- agy reads `AGENTS.md` and `GEMINI.md`. In a project with neither, it gets the text of `CLAUDE.md` when the thread starts, at most 64 KB of it, and none when `CLAUDE.md` is a link out of the folder.
- agy does not read `.claude/skills` or `.claude/commands`, so an action's `/work 12` reaches it as plain text. It runs a skill in the repository's `.agents/skills/<name>/SKILL.md` as `/<name>`: put the skill there too, or give an action that runs on agy a command in words.

A thread on Codex needs `codex` on PATH, 0.180.0 or newer, signed in with ChatGPT. Without that its start fails and says what to do: install codex, run `codex update`, or run `codex login` in a terminal; the model menu shows the same reason in place of the models. A codex signed in with an API key is refused, since each message would cost money. orchestrator never signs in for you. What differs from a thread on Claude:

- It runs at most 3 subagents of its own at once, at every model. The chat shows the name of a subagent's task and not its prompt, which codex tells nobody. A subagent has the thread's access, and its asks reach you as the thread's do. Stop ends the turn and leaves the subagents running, and Sleep ends them. *Edit from here* works only once they have ended, and ends the commands they left. When a subagent ends after the turn, codex says nothing about it until your next message.
- A fork takes the whole turn of the reply you fork at, with the messages you sent while that turn ran. While that turn still runs, Fork is refused with `Fork when the turn ends`.
- *Edit from here* leaves the files as they are and ends the commands codex still ran in the background. A message you sent while a turn ran cannot be edited, since codex goes back only to before a whole turn: edit the message before it that started a turn.
- Its row shows its tokens and no cost, since your ChatGPT plan pays for its models. A sum with such tokens in it says that they have no known price.
- Fast mode is off.
- The Usage window shows the limits of its plan, each by the time it covers, such as *30 days*; reading them uses no quota.
- A Supervised or Read thread runs in codex's read-only sandbox, where it may read files unasked. A command that writes or needs the network asks you first, and so does each edit; a Read thread's edits are refused. `gh issue create`, `gh issue comment`, `gh issue edit` and, for a thread with a browser, `agent-browser`, each as one plain command with no shell syntax, and orchestrator's own tools run unasked. The card of an ask shows what the call lets run and, apart from it, codex's own reason. A command that your own rules in `~/.codex/rules` allow runs outside the sandbox with no ask at every access, Read too. A Full thread has no sandbox. A change to or from Full starts codex again with its conversation, as with claude, and ends the commands it still ran.
- An answer to a question that codex marks as secret is not kept in the thread's chat, but codex keeps it in its own session file.
- codex reads `AGENTS.md`, and `CLAUDE.md` in a folder that has none, at most 256 KB in all. When a `CLAUDE.md` is a link out of the project, codex reads no `CLAUDE.md` there.
- Your own `~/.codex/config.toml` still counts, with its MCP servers and hooks. A repository's `.codex/config.toml` counts only when you trusted the repository in codex yourself: orchestrator never makes one trusted.
- codex does not read `.claude/skills` or `.claude/commands`, so an action's `/work 12` reaches it as plain text. It knows the skills in the repository's `.agents/skills`: put the skill there too, or give an action that runs on codex a command in words.

### Where a thread runs

A thread runs in one folder from its start, and a wake starts it there again.

- An issue thread, at every access, runs in its own worktree on the issue's branch, `issue-<n>`.
- A thread with no issue runs where `new_thread_place` says, at every access. Unset or `worktree`, it runs in its own worktree on a temporary branch, `thread-<token>`, which the thread renames with the `branch` tool before its first commit. `project`, it runs in the project folder, on the branch checked out there. This holds for the composer, the `new_thread` tool and a thread started from a note alike. A child runs where `delegate`'s `where` puts it; with `worktree` it gets a branch named from its title: `Fix the login button!` is `fix-the-login-button`, at most 40 characters, `thread` for a title with no letters or digits, and `fix-the-login-button-2`, `-3`… while a local or origin branch has the name.
- The set-up thread runs in the project folder.

The worktree is `<project>/trees/<branch>`. Before it makes the first one, orchestrator adds `/trees/` to the repository's `.git/info/exclude`, which is never committed, so the worktrees stay out of `git status` and `git add -A`; it never edits a `.gitignore`. A branch that exists, locally or on origin, is checked out there as it is and never reset; an issue's branch that this clone has no copy of is looked for on origin first, which costs one fetch before the worktree; a fetch that fails for any reason but a missing branch (offline, a refused login) starts a new branch from the default branch as last fetched (the local copy of origin's, else the local one) instead, and the thread's chat says `Could not reach origin; started from <default branch> as last fetched`. A branch named from a thread's title is new: orchestrator does not ask origin for it, which would cost a round trip that nearly always fails, so a branch of that name that exists only on origin, pushed from another clone this one has not fetched, is not found: the thread gets a new local branch of that name, and its push is refused until the two are put together. A new branch is cut from the local `origin/<default branch>` (the local default branch when origin has none) with no fetch before it, so it starts at once; orchestrator then fetches the default branch in the background, for the next new branch, and a fetch that fails is only logged. A branch that a worktree already has checked out, such as one you made by hand, runs the thread in that worktree, and orchestrator never removes it. A branch that another thread works on, running or asleep, is refused with `Thread <n> works on <branch>`. A folder already at `<project>/trees/<branch>` that is no worktree of the branch stops the start, and orchestrator leaves it as it is. A project that is not a git repository runs every thread in its folder.

A start that is not listed in the app (a child's, for one) and fails after orchestrator made the worktree removes that worktree with `git worktree remove`, never forced, so one with changes stays; the branch stays too. A thread started from the app that fails keeps its worktree for the retry; Stop on a thread that starts removes it the same way, after the checks of a clean-up, and a delete of the failed or cancelled start with the box ticked does too. A fork runs in its thread's folder and has no branch of its own.

A thread's branch is the one orchestrator made its worktree on, the one it reported with the `track` tool, or the one it renamed with the `branch` tool; the folder the agent works in never changes it. A thread in the project folder has no branch, and so no pull request and no clean-up, until it calls `track`. `track` refuses the default branch, a branch another thread works on (`Thread <n> works on <branch>`), a fork and a Read thread (`A Read thread works on no branch`). When the thread's own worktree has the branch checked out, the record of the worktree follows it.

### Keeping the Mac awake

While a thread of any project is working and `keep_mac_awake` is on (the default), the app runs `caffeinate -i -w <app pid>`: the Mac does not idle-sleep and the display still may. It does not stop a closed lid from sleeping the Mac unless the Mac is in clamshell mode (external display and power connected), and it does not stop a manual sleep or a sleep from low battery.

### GitHub

The app needs a GitHub token with the `repo` and `read:org` scopes. At its start it takes the first it finds: `GH_TOKEN` or `GITHUB_TOKEN` in its own environment, the login of `gh` (`gh auth token`), or the one in the 1Password item of the plugin for `gh`, for which 1Password asks you to approve orchestrator; you have 2 minutes. `op plugin init gh` sets the plugin up: the app reads the `token` field of the default credential in `~/.config/op/plugins/gh.json` with `op read`, so no other program than `op` holds the token on its way. The token stays in the app's memory: it is never written to a file or a log, and no thread gets it.

Without a token the app opens all the same and shows "GitHub is not connected", with the reason and Retry. The same shows when GitHub refuses the token, as when it expired.

`gh` and `git` in a thread work as usual, over HTTPS, also for a remote with an SSH address: they send their requests to the app, which adds the token. The app passes on every read, and only the writes a thread needs: issues, comments, labels, pull requests, reviews, releases, runs of a workflow and new repositories. It refuses the rest, and always refuses to merge a pull request, to mark one ready and to request reviewers, which are yours. A Read thread reads, and may file, comment on and label issues with `gh issue`; it cannot push. While the app is closed, `gh` and `git` in a thread fail at once. A terminal you open in the app is not a thread: it uses your own `gh` and `git`.

A fine-grained token works too, but cannot read checks, so pull requests show without them. GitHub also says that a repository does not exist when the token may not see it.

### Where things are stored

`<key>` is the project name, lower-cased, with other characters as `-`.

| What | Where |
|---|---|
| notes, note images, media, digest | `<data_dir>/<key>/` (`data_dir` defaults to `~/.local/share/orchestrator`) |
| the event log, which holds all stats: one file of events per machine per day, gzipped from the day before yesterday | `<data_dir>/<key>/events/YYYY-MM-DD.<machine>.jsonl[.gz]` |
| PR tracking, clean-up log, the worktrees orchestrator made (`worktrees.json`), browser profile, thread temp folders, chat logs (`chats/`) | `~/.local/share/orchestrator/<key>/` |
| state files, sockets (each thread's host under `hosts/<first 8 hex characters of the key's SHA-256>/`), the way of each thread to GitHub (`gh.sock`, `github/`), tmux config, last project, release check, this machine's id (`machine-id`) | `~/.local/state/orchestrator` |

## Agent tools

A thread reaches the app through the tools of its orchestrator MCP server, not through a command; Claude names each one `mcp__orchestrator__<name>`. A call acts as the thread that makes it, in that thread's project, whatever its input says, and an input with a field the tool does not take is refused.

| Tool | Input | Does |
|---|---|---|
| `note` | `text` | adds a note (at most 64 KB) to the thread's project |
| `issue` | `number`, `prompt` | starts the issue's thread, as the queue does; one whose thread runs is reported as running and gets nothing, and one whose thread is asleep has it woken. `prompt`, at most 6 KB, is the new or woken thread's handover. A new thread started by a thread gets the lower of its action's access and the caller's, so an id that is not a running thread starts none, a Read caller starts a Read thread and a Full caller starts a Supervised action's thread as Supervised. A sleeping thread that is Full access is refused from a thread that is not Full (`A thread that is not Full access cannot start one that is`) |
| `new_thread` | `title`, `prompt`, `access`, `model`, `effort`, `orchestrator` | starts a thread with no issue, where `new_thread_place` says, and gives it `prompt`, at most 6 KB, framed as the caller's handover and sent. `access` is `read`, `supervised` or `full`, by default the caller's, and refused above it (`A thread with supervised access cannot start a thread with full access`). `model` picks the agent and its model, by default the owner's default model, and `effort` one of the model's levels; an unknown model is refused with the ids of every agent. With `orchestrator` true the new thread is an orchestrator, which runs Read, and `access` is its grant, `supervised` or `full`, so a Read caller that is no orchestrator cannot start one (`An orchestrator's children get Supervised or Full access`) |
| `show` | `file` or `text`, `caption` | files media for the thread: an image, or a text file under 64 KB, by its absolute path, or a text card. A file must lie, after symlinks are resolved, in the thread's folder, the project folder or the thread's own temp folder; any other path is refused. `caption` is at most 1 KB |
| `track` | `branch` | makes the branch the thread's; see [Where a thread runs](#where-a-thread-runs) |
| `branch` | `name` | renames the branch the thread works on, when orchestrator made it for the thread; refused for a branch origin has, an issue's branch, a name another branch has and the default branch. Answers `renamed <old> to <new>` |
| `refresh` | none | reloads the issues and the pull requests |
| `browser` | `action` (`open`, `screenshot` or `close`), `url`, `front`, `caption`, `full` | opens `url` in the thread's browser window, raised in front with `front`, or a blank tab with no `url`; files a screenshot of it as media, the whole page with `full`; or closes the window. A call may take 75 s |

agy ends a tool call after 3 minutes, so there `wait` answers before that, says that the thread still runs, and the agent calls it again.

A Read thread runs every tool but `show`, `track` and `branch` without asking; for those three the owner gets an approval card. An orchestrator, which Home's Orchestrate mode or `new_thread` with `orchestrator` starts, runs Read and stays in plan mode, but `delegate`, `send`, `new_thread` and `issue` treat it as having its grant, the access picked in the composer or given to `new_thread`: its children get up to that access, and by default get it. The orchestration tools, `delegate`, `threads`, `read`, `send`, `wait` and `stop`, start and follow child threads; each tool's text is in `internal/prompts/tool-<name>.md`.

## Environment

| Variable | Does |
|---|---|
| `ORCHESTRATOR_CONFIG` | the config file to use |
| `ORCHESTRATOR_BROWSER` | the browser to drive, as a path; by default `Google Chrome for Testing.app` in `~/Applications` or `/Applications`, which `install.sh` installs. Another app may use the same one: the binary is shared, but each project's profile and `browser-port` file live in orchestrator's own folders. orchestrator never falls back to another browser: macOS sends clicked links to any running copy of your default browser's app, and one that orchestrator runs has no window to show them |
| `ORCHESTRATOR_AGENT_BROWSER` | the `agent-browser` that threads drive their browser tab with, as a path; by default the one in the app bundle's `Contents/Helpers`. Without one, threads start with no browser |
| `ORCHESTRATOR_DIR` | the project folder to start in, instead of the current folder |
| `ORCHESTRATOR_TMUX_SOCKET`, `ORCHESTRATOR_STATE_DIR`, `ORCHESTRATOR_DEV_DATA_DIR` | the tmux socket, the state folder, and one folder in place of both data folders; for tests |
| `ORCHESTRATOR_GITHUB` | `off` keeps the app from asking for a GitHub token, so it runs with GitHub not connected; for tests |
| `GH_TOKEN`, `GITHUB_TOKEN` | the GitHub token to use; the app takes it out of its environment at the start, see [GitHub](#github) |
| `ORCHESTRATOR_BROWSER_HEADLESS` | `1` starts the browser with no windows; for tests |
| `ORCHESTRATOR_HTTP` | `127.0.0.1:PORT` serves the real front end over HTTP instead of opening the window, on a loopback address only and behind a token printed at start; for checks, see `docs/testing.md` |
| `ORCHESTRATOR_THREAD`, `ORCHESTRATOR_CONTROL`, `ORCHESTRATOR_MCP_TOKEN`, `ORCHESTRATOR_PROJECT` | set by the app, never by you: a thread's processes get the first two (its id and the control socket's path), its tools' server also gets the token that names the thread and, for an agent that ends a long tool call, that limit in `ORCHESTRATOR_TOOL_LIMIT`, and a shell gets `ORCHESTRATOR_PROJECT`. Tests unset them, since a thread of a running app has them |
