export type State = 'waiting' | 'working' | 'idle' | 'settled'

// How far the start of a thread has got: '' once it runs, 'starting' while its worktree, its agent or its first message
// is on the way, 'failed' when a step failed and 'cancelled' when the owner stopped it, which a retry goes on from.
export type StartState = '' | 'starting' | 'failed' | 'cancelled'

// Access is what a thread may do without asking the owner.
export type Access = 'read' | 'supervised' | 'full'

export type PR = {
  number: number
  url: string
  state: 'draft' | 'open' | 'merged' | 'closed'
  checks: 'none' | 'pending' | 'passing' | 'failing'
  comments: number
  updatedAt: number
  conflicting: boolean
  title: string
  review: '' | 'approved' | 'changes' | 'commented'
  failedChecks: string[]
  runningChecks: number
  passedChecks: number
  newComments: number
}

// RepoPull is an open pull request of the repository; thread is the thread that tracks its branch, '' for none.
export type RepoPull = {
  number: number
  title: string
  draft: boolean
  branch: string
  url: string
  author: string
  createdAt: number
  updatedAt: number
  labels: string[]
  // asked is the logins whose review is asked for.
  asked: string[]
  thread: string
}

// RepoPulls is the open pull requests the app knows, and why the latest read of them failed, '' when it did not.
export type RepoPulls = { pulls: RepoPull[]; error: string }

export type BranchStatus = {
  base: string
  unpushed: number
  uncommitted: number
  ahead: number
  behind: number
  notInMain: number
}

// FileEntry is a file or folder of the Files view's tree: its path, relative to the folder, and whether git ignores it
// (desktop/chat.FileEntry).
export type FileEntry = { path: string; dir: boolean; ignored: boolean }

// FileListing is entries of a folder, sorted by path; truncated says there are more (desktop/chat.FileListing).
export type FileListing = { entries: FileEntry[]; truncated: boolean }

// FileContent is a file as the Files view shows it (desktop/chat.FileContent). A text file has its first 1 MiB at most
// in text, and truncated says it was cut; size is its own size in bytes. An image has its mime type and its bytes as
// base64 in data. A binary file has neither.
export type FileContent = { kind: 'text' | 'image' | 'binary'; text: string; size: number; truncated: boolean; mime: string; data: string }

// FileChip is what is at a path a chat message names (desktop/chat.FileChip). path is the path as asked and abs the path
// made absolute. A path that is in the thread's folder has inside set and rel, its path from the folder, '' for the
// folder itself. size is a file's size in bytes. exists is false for a path with nothing there, or nothing but a file or
// a folder.
export type FileChip = { path: string; exists: boolean; dir: boolean; size: number; abs: string; inside: boolean; rel: string }

// Capabilities are the features not every agent has (internal/agent.Capabilities).
export type Capabilities = { rewindFiles: boolean; rewindConversation: boolean; fork: boolean; fastMode: boolean; signIn: boolean; readsUnasked: boolean }

// Effort is a reasoning effort and what the owner sees it called.
export type Effort = { id: string; label: string }

// Model is a model an agent takes (internal/agent.Model): name in the model menu, short in labels, and full the id the
// agent reports it by, which is id unless id is an alias. efforts are the ones it takes, weakest first.
export type Model = { id: string; name: string; short: string; full: string; efforts: Effort[]; fast: boolean }

// ThreadAgent is an agent a thread can run.
export type ThreadAgent = Pick<Thread, 'provider' | 'providerLabel' | 'capabilities'>

// Agent is an agent with the models the menu offers, none until it gave them. A model's id starts with its agent's
// provider and "/", but for the default agent's, the first of the list. modelsError is why its latest answer gave none.
export type Agent = ThreadAgent & { models: Model[]; modelsError?: string }

export type Thread = {
  id: string
  project: string
  n: number
  title: string
  provider: string // the agent the thread runs, as claude
  providerLabel: string // the agent's name in a sentence, as Claude
  capabilities: Capabilities
  state: State
  detail: string
  lastEventAt: number
  workingSince: number // when the stretch of work the thread shows began, 0 unless its state is working
  createdAt: number // the thread's first start
  issue: number
  model: string
  effort: string
  fast: boolean
  branch: string
  worktree: string
  pr: PR | null
  git: BranchStatus | null
  prAttention: '' | 'checks' | 'comments'
  cleanup: '' | 'pending' | 'blocked' | 'ask'
  cleanupReason: string
  browser: boolean
  evidence: number
  access: Access
  action: string
  forkOf: string // the thread this one was forked from, '' when none
  forkAt: string // the uuid of the reply the fork's chat was cut at, '' when none
  pin: string // the order key of the owner's pin, the smallest first; '' when not pinned
  parent: string // the thread that delegated to this one, '' for a thread the owner started
  side: boolean // a side chat of the thread forkOf, which shows only in that thread's right panel
  grant: Access | '' // set only for an orchestrator, which runs Read: the most access a thread it starts may have
  tokens: number
  cost: number
  unpriced: number // the tokens that have no known price, which cost leaves out
  memory: number
  subagents: number // the subagents its Claude runs in the background, which a settle stops
  start: StartState // a thread that starts shows as working, and one whose start failed as waiting
  startError: string // why the start failed, or 'Start cancelled' and what keeps its worktree; '' unless start is 'failed' or 'cancelled', or the thread runs and the messages held for it were not sent
  setup: '' | 'running' | 'failed' // the project's set-up command in the new worktree, which runs in a terminal while the agent works
  setupExit: number // the exit code of a failed set-up command
  setupProblem: string // why a set-up command that could not start did not, '' otherwise
  setupShell: string // the terminal it runs in, which stays open for a failed one
  startQueue: string[] // what was sent while it starts, which the agent gets after the first message
  firstMessage: string // the message the thread starts with, shown as sent in its chat until the thread runs
  firstFiles: string[] // the paths of the images sent with it
}

// What a delete of a thread would take with it, as DeletePlan says.
export type DeletePlan = {
  worktrees: number // the worktrees orchestrator made for the thread and its descendants that no other thread and no shell works in
  children: string[] // the titles of the asleep descendants that go with the thread, nearest first
  kept: string // why a delete with the box would be refused by a check that needs no network, as the delete says it; '' when none
  refused: string // why a delete is refused now, as the delete says it, as while a child runs; '' when it may start
  branchGoes: '' | 'worktree' | 'thread' // how the thread's branch goes, when orchestrator cut it, it has no commits and origin has no copy of it: with the worktree the box takes, or with the thread, as its worktree went before; '' when it stays
}

// One port a server the thread started listens on.
// started is when the server's process started, in ms since the epoch.
export type Server = {
  port: number
  pid: number
  command: string
  started: number
}

export type Changes = {
  base: string
  added: number
  removed: number
}

export type Memory = {
  app: number
  browsers: number
  threads: number
  total: number
  machine: number
}

export type Project = {
  key: string
  name: string
  dir: string
  repo: string
  // The colour of its tile, one of PROJECT_COLORS or a hue from 0 to 359; '' for a project the config does not hold.
  color: string
}

// ModelChoice is a model and an effort; '' where nothing sets one.
export type ModelChoice = { model: string; effort: string }

// Place is where a new thread runs: its own worktree or the project folder.
export type Place = 'worktree' | 'project'

// ThreadStart is what the owner chose for a new thread; empty fields leave the choice to the defaults.
export type ThreadStart = { prompt: string; model: string; effort: string; fast: boolean; images: ChatImage[] }

export type Note = {
  id: string
  text: string
  createdAt: number
  updatedAt: number
  pinned: boolean
  archived: boolean
  images: string[]
}

export type IssueType = 'bug' | 'feature' | 'refactor' | 'chore' | ''

export type Issue = {
  number: number
  title: string
  type: IssueType
  section: string
  actions: string[]
  // access is the access the default action starts its thread with.
  access: Access
  moves: string[]
  url: string
  threadId: string
  author: string
  assignees: string[]
  labels: string[]
  ignored: string[]
  createdAt: number
  updatedAt: number
}

export type IssueComment = {
  author: string
  createdAt: number
  bodyHTML: string
}

export type IssueDetail = {
  number: number
  bodyHTML: string
  comments: IssueComment[]
}

// Shell is one shell of the current project, with the folder it started in. command is the process in
// front in it, such as zsh, vim or node; busy says it is not the login shell.
export type Shell = { id: string; folder: string; command: string; busy: boolean }

export type Snapshot = {
  project: Project
  projects: Project[]
  threads: Thread[]
  notes: Note[]
  shells: Shell[]
  machine: string
}

// installed: the new bundle is in place, and only the restart into it failed.
export type UpdateStatus = 'idle' | 'checking' | 'available' | 'downloading' | 'downloaded' | 'failed' | 'installed'

// version is the newer release, '' when none is known. percent is how far its download got, -1 while the size is
// unknown. failedStep says which step a failed state failed at, '' in any other state. error is why the last action
// failed.
export type UpdateState = { status: UpdateStatus; version: string; percent: number; failedStep: '' | 'download' | 'install'; error: string }

export type ThemeSetting = 'system' | 'light' | 'dark'

export type DarkTheme = 'black' | 'midnight' | 'umber' | 'linen-dark' | 'upscope-dark'

export type LightTheme = 'light' | 'linen' | 'midnight-light' | 'umber-light' | 'upscope-light'

export type ThemeName = DarkTheme | LightTheme

export type CleanupMode = 'auto' | 'manual'

export type CleanupSettings = { merge: CleanupMode; close: CleanupMode }

export type CleanupEvent = keyof CleanupSettings

export type DigestSchedule = 'weekly' | 'off'

export type Settings = {
  theme: ThemeSetting
  darkTheme: DarkTheme
  lightTheme: LightTheme
  // darkAccent and lightAccent are the accent each appearance shows, as #rrggbb; '' is the theme's own.
  darkAccent: string
  lightAccent: string
  textScale: number
  keepAwake: boolean
  cleanup: CleanupSettings
  browserEnabled: boolean
  digestSchedule: DigestSchedule
  // threadPlace is where a new thread with no issue starts and threadAccess the access it starts with; '' is unset,
  // a worktree and Supervised.
  threadPlace: Place | ''
  threadAccess: Access | ''
  dataDir: string
  dataDirFixed: boolean
  // editorApp is the macOS app that opens a thread's folder.
  editorApp: string
  // projectsDir is the folder a new project is made in; '' is unset, ~/code.
  projectsDir: string
}

// NewProjectOptions is what the add-project view needs before it shows.
export type NewProjectOptions = {
  root: string
  nameMax: number
  // startFolder is where the folder browser starts, with a trailing slash.
  startFolder: string
}

export type FolderEntry = { name: string; path: string }

// FolderListing is the folders in a folder; dir and parent end in a slash and parent is '' for the root.
export type FolderListing = { dir: string; parent: string; exists: boolean; entries: FolderEntry[] }

export type NewProject = { snapshot: Snapshot; dir: string; commitError: string }

export type DataDirChoice = {
  dir: string
  empty: boolean
}

export type LedgerRow = {
  project: string
  prompts: number
  threads: number
  issueThreads: number
  workMs: number
  prsOpened: number
  prsMerged: number
  prsClosed: number
  issuesFiled: number
  issuesClosed: number
  threadMs: number
  avgThreadMs: number
  avgLeadMs: number
  tokens: number
  cost: number
  unpriced: number // the tokens that have no known price, which cost leaves out
}

export type UsageRow = {
  model: string
  effort: string
  threads: number
  tokens: number
  input: number
  output: number
  cacheRead: number
  cacheWrite: number
  thinking: number
  cost: number
  unpriced: number // the tokens that have no known price, which cost leaves out
}

export type WorkRow = {
  project: string
  issue: number
  thread: string
  title: string
  threads: number
  tokens: number
  cost: number
  unpriced: number // the tokens that have no known price, which cost leaves out
  lastAt: number
}

export type DayFigures = {
  day: string
  prompts: number
  workMs: number
  cost: number
}

export type Ledger = {
  days: number
  since: string
  totals: LedgerRow
  projects: LedgerRow[]
  previous: LedgerRow
  perDay: DayFigures[]
  usage: { totals: UsageRow; byModel: UsageRow[]; pricesAsOf: string }
  work: WorkRow[]
}

// LimitWindow is one plan limit: group is the models it is for, '' when it is for all; name is five_hour, seven_day, model:<name> or spend; left is the percent left, 0 to
// 100; resetsAt is unix ms, 0 when the agent does not say.
export type LimitWindow = {
  group: string
  name: string
  label: string
  left: number
  resetsAt: number
}

// GitHubStatus says whether the app holds the owner's GitHub token (desktop/github.Status); reason is why it does not, in
// a sentence.
export type GitHubStatus = { state: 'connecting' | 'connected' | 'missing'; reason: string }

// Limits are one provider's plan limits as last read (desktop/limits.Limits); provider is its id, providerLabel its
// name. at is when a value last came, unix ms, 0 before any; unsupported says that this version of the agent does not
// report its plan usage, so the windows are what its turns told of; error is why the latest read failed, '' when it did not.
export type Limits = {
  provider: string
  providerLabel: string
  windows: LimitWindow[]
  at: number
  unsupported: boolean
  error: string
}

export type Cleanup = {
  at: number
  threadTitle: string
  issue: number
  pr: number
  // url is the PR's page; '' for a clean-up with no PR.
  url: string
  merged: boolean
  status: 'done' | 'blocked'
  removed: string[]
  reason: string
}

export type BrowserState = {
  id: string
  open: boolean
  url: string
  title: string
  loading: boolean
  error: string
  loadedAt: number
  pages: number
  console: string[]
}

export type Evidence = {
  id: string
  kind: 'image' | 'text'
  url: string
  text: string
  caption: string
  source: 'agent' | 'user'
  at: number
}

export type DigestItem = {
  id: string
  title: string
  why: string
  url: string
  source: string
  at: number
  noteId: string
}

export type Digest = {
  running: boolean
  startedAt: number
  tools: number
  lastRunAt: number
  nextRunAt: number
  error: string
  stoppedAt: number
  project: string
  items: DigestItem[]
}

export type Change = {
  scope: string
  text: string
  issue: number
  url: string
}

export type ReleaseSection = { title: string; changes: Change[] }

export type Release = {
  version: string
  date: string
  sections: ReleaseSection[]
}

// ChatKind is what a chat event is. A delta, a thinking event (a thinking block's start, with no text, or a piece of its
// text) and a thought with no text are never logged and have seq 0; a thought ends a thinking block, with its text. A
// task_start and task_end are a task Claude runs in the background, beside its turns, starting and ending, a subagent
// or a shell among them: parent is the call that started it, and a task_start's tool is its kind, local_bash for a
// shell. A tasks event is Claude's whole list of them, input a list of {id, kind, agent}. A cancel is Claude
// withdrawing the approval id: it no longer waits on an answer. A note is what the app wrote into the chat before the
// agent ran, in text. A usage is what a model call used, for an agent that keeps no transcript; the chat does not show it.
export type ChatKind =
  | 'init'
  | 'user'
  | 'delta'
  | 'thinking'
  | 'thought'
  | 'message'
  | 'tool_use'
  | 'tool_result'
  | 'approval'
  | 'answer'
  | 'turn_end'
  | 'draft'
  | 'queued'
  | 'unsent'
  | 'interrupt'
  | 'commands'
  | 'compact'
  | 'mode'
  | 'start'
  | 'task_start'
  | 'task_end'
  | 'rewind'
  | 'exit'
  | 'cancel'
  | 'tasks'
  | 'note'
  | 'usage'

// ChatEvent is one event of a thread's chat; a field the event does not use is left out.
export type ChatEvent = {
  seq: number
  at: number
  kind: ChatKind
  id?: string
  uuid?: string
  parent?: string
  text?: string
  tool?: string
  input?: unknown
  error?: boolean
  cost?: number
  files?: string[]
  // stop is set on an exit the host made itself, which is no error: a settle, or a restart whose text is the access
  // the thread starts again with; and on a task_end, for a task that was stopped.
  stop?: 'settle' | 'restart' | 'stopped'
  // quiet is set on a task_end the agent tells of in no turn of its own, and on the turn_end the host logs once the last
  // subagent of such an agent ended with no turn running.
  quiet?: boolean
  // agent is the id of the Agent call whose subagent sent the event, missing for the thread's own Claude.
  agent?: string
  // from is the thread that sent a user or queued message, or that asked for an interrupt; left out for the owner or
  // the app.
  from?: string
  // body is the bare words of a message that text frames for Claude, one from a thread or one that carries side chats,
  // and result marks a child's result.
  body?: string
  result?: boolean
  // notes are, on an approval, what the app tells the owner beside the call, a line each. Its text is the agent's own
  // reason for the call, which vouches for nothing.
  notes?: string[]
  // provider and providerLabel are a start's: the agent of the run it begins and its name in a sentence, missing in an
  // older log, where it is Claude.
  provider?: string
  providerLabel?: string
  // fresh is set on a start that begins a new conversation, as after a change of the thread's agent, and copied on one a
  // fork has from its source.
  fresh?: boolean
  copied?: boolean
  // cwd, origin and model are an init's: the folder Claude works in, the folder it started in and the model it runs. A
  // start has the model too when the owner changed the thread to it.
  cwd?: string
  origin?: string
  model?: string
  // cut is set on a tool call or result whose text the app cut at 64 KB for the window; the text ends with "(cut at 64 KB)".
  cut?: boolean
  // apiError is the error Claude's API gave for a message, as 'authentication_failed' for a turn run signed out.
  apiError?: string
}

// ChatImage is an image attached to a message: its bytes in base64 and its type.
export type ChatImage = { base64: string; mime: string }

// FilesRewind is what Edit from here offers for a thread's files. offered is false for a thread in the project folder,
// whose files a rewind never touches. reason says why they cannot be rewound, '' when they can; files, by absolute
// path, insertions and deletions are what a rewind of them would change.
export type FilesRewind = { offered: boolean; reason: string; files: string[]; insertions: number; deletions: number }

// ChatSent is a message the thread took: the id it is logged under, and what the user should know when only its text
// went out.
export type ChatSent = { id: string; notice?: string }

// Pending is the approval a thread waits on; id is the thread's and request the approval's. input is the tool's, for a
// card that answers the approval away from the thread's chat; null when the log holds none, or when its JSON is over
// 64 KiB, which inputTooLarge says. notes and reason are the approval event's notes and text.
export type Pending = {
  id: string
  request: string
  tool: string
  summary: string
  kind: 'tool' | 'question' | 'plan'
  input: unknown
  inputTooLarge: boolean
  notes: string[]
  reason: string
}

export type ChatUpdate = { id: string; events: ChatEvent[] }

export type ProjectList<T> = { project: string; items: T[] }

export type Warning = {
  source: 'tmux' | 'github' | 'pull requests' | 'worktrees' | 'config' | 'agent'
  message: string
}

// AuthStatus is whether Claude is signed in, with the sign-in method and the account's email ('' when signed out).
export type AuthStatus = { loggedIn: boolean; method: string; email: string }

// AuthLogin is where a sign-in stands. url is the link the sign-in prints for when the browser did not open.
export type AuthLogin = { state: 'starting' | 'waiting' | 'done' | 'failed' | 'cancelled'; url: string; error: string }

export type EventMap = {
  // A thread's own events; its id holds a slash, which keeps 'chat:pending' out of the pattern.
  [k: `chat:${string}/${string}`]: ChatUpdate
  'chat:pending': { id: string; pending: Pending | null }
  threads: ProjectList<Thread>
  shells: ProjectList<Shell>
  projects: Project[]
  notes: ProjectList<Note>
  issues: ProjectList<Issue>
  cleanups: ProjectList<Cleanup>
  warnings: Warning
  // 'delete:refused' says a delete that had started was refused, with the reason; the thread's row is back on the list.
  'delete:refused': { id: string; project: string; error: string }
  // 'delete:done' says a delete that had started is finished: the thread and its descendants are gone.
  'delete:done': { id: string; project: string }
  // 'forget:refused' says a forget that had started was refused, with the reason; the project is back on the list.
  'forget:refused': { project: string; error: string }
  // 'forget:done' says a forget that had started is finished: the project and its threads are gone.
  'forget:done': { project: string }
  awake: boolean
  memory: Memory
  network: { online: boolean }
  github: GitHubStatus
  evidence: { id: string; items: Evidence[] }
  digest: Digest
  'browser:state': BrowserState
  'term:exit': { id: string }
  attention: {
    id: string
    state: 'waiting' | 'replied' | 'opened' | 'pr' | 'evidence'
  }
  update: UpdateState
  limits: Limits
  'auth:login': AuthLogin
}
