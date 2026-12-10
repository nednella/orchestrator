import { approvalLine } from './chatQuestions.ts'
import type { AgentItem } from './chatTimeline'
import { folderName } from './terminalGroups.ts'
import type { Changes, Pending, PR, Server, Thread } from './types'

const CARD_WIDTH = 280
const CARD_GAP = 12
const CHAT_LANE_PAD = 16
const CARD_CLEARANCE = 32
// CARD_ROOM is the width the card takes from the chat beside it: the card, its gap to the edge and its clearance.
export const CARD_ROOM = CARD_WIDTH + CARD_GAP + CARD_CLEARANCE
const MIN_CHAT_WIDTH = 640
const MIN_HEIGHT = 160

// CardFacts is what the thread's context card knows beside the thread itself. folder is the full path the thread
// works in, and editor the app that opens it, '' while the card does not know which; the parent is the thread it was
// delegated from or forked from, forks are the threads forked from it, and sideChats its side chats.
export type CardFacts = {
  machine: string
  folder: string
  editor: string
  issueTitle: string
  changes: Changes | null
  servers: Server[]
  agents: AgentItem[]
  children: Thread[]
  parent: Thread | null
  forks: Thread[]
  sideChats: Thread[]
}

export type CardRow =
  | { kind: 'workspace'; key: string; machine: string; folder: string; worktree: string }
  | { kind: 'editor'; key: string; editor: string }
  | { kind: 'branch'; key: string; branch: string }
  | { kind: 'changes'; key: string; changes: Changes }
  | { kind: 'pr'; key: string; pr: PR }
  | { kind: 'issue'; key: string; number: number; title: string }
  | { kind: 'server'; key: string; server: Server }
  | { kind: 'thread'; key: string; relation: 'parent' | 'child' | 'fork'; thread: Thread }
  | { kind: 'finished'; key: string; children: Thread[]; agents: AgentItem[] }
  | { kind: 'agent'; key: string; agent: AgentItem }
  | { kind: 'sideChat'; key: string; thread: Thread }

export type CardSection = { key: 'workspace' | 'git' | 'servers' | 'lineage' | 'sideChats'; heading: string; rows: CardRow[] }

const present = <T>(row: T | false): row is T => row !== false

// cardSections are the card's sections in order, each with only the rows that have data, and only the sections that
// have a row: a fact the app does not know yet shows nothing.
export function cardSections(s: Thread, f: CardFacts): CardSection[] {
  const workspace: (CardRow | false)[] = [
    (f.machine !== '' || f.folder !== '') && { kind: 'workspace', key: 'workspace', machine: f.machine, folder: f.folder, worktree: s.worktree },
    f.folder !== '' && { kind: 'editor', key: 'editor', editor: f.editor },
  ]
  const git: (CardRow | false)[] = [
    s.branch !== '' && { kind: 'branch', key: 'branch', branch: s.branch },
    f.changes !== null && f.changes.base !== '' && { kind: 'changes', key: 'changes', changes: f.changes },
    s.pr !== null && { kind: 'pr', key: 'pr', pr: s.pr },
    s.issue > 0 && { kind: 'issue', key: 'issue', number: s.issue, title: f.issueTitle },
  ]
  const thread = (relation: 'parent' | 'child' | 'fork', t: Thread): CardRow => ({ kind: 'thread', key: `${relation}-${t.id}`, relation, thread: t })
  const sleeping = f.children.filter((c) => c.state === 'settled')
  const awake = f.children.filter((c) => c.state !== 'settled')
  const ended = f.agents.filter((a) => a.state !== 'running')
  const lineage: CardRow[] = [
    ...(f.parent ? [thread('parent', f.parent)] : []),
    ...[...awake.filter((c) => c.state === 'waiting'), ...awake.filter((c) => c.state !== 'waiting')].map((c) => thread('child', c)),
    ...f.agents.filter((a) => a.state === 'running').map((a): CardRow => ({ kind: 'agent', key: `agent-${a.id}`, agent: a })),
    ...(sleeping.length + ended.length > 0 ? [{ kind: 'finished' as const, key: `finished-${s.id}`, children: sleeping, agents: ended }] : []),
    ...f.forks.map((fork) => thread('fork', fork)),
  ]
  const sections: CardSection[] = [
    { key: 'workspace', heading: '', rows: workspace.filter(present) },
    { key: 'git', heading: '', rows: git.filter(present) },
    { key: 'servers', heading: 'Servers', rows: f.servers.map((server) => ({ kind: 'server', key: `server-${server.port}`, server })) },
    { key: 'lineage', heading: lineageLabel(f), rows: lineage },
    { key: 'sideChats', heading: sideChatsHeading(f.sideChats), rows: f.sideChats.map((s): CardRow => ({ kind: 'sideChat', key: `side-${s.id}`, thread: s })) },
  ]
  return sections.filter((section) => section.rows.length > 0)
}

// cardLineage is the threads around s among threads: the thread that delegated it, else the one it was forked from,
// then its delegated children and the threads forked from it.
export function cardLineage(s: Thread, threads: Thread[]): Pick<CardFacts, 'parent' | 'children' | 'forks'> {
  const from = s.parent || s.forkOf
  return {
    parent: (from && threads.find((x) => x.id === from)) || null,
    children: threads.filter((x) => x.parent === s.id),
    forks: threads.filter((x) => x.forkOf === s.id),
  }
}

// childWork is what a delegated child's row shows of its work: its current step, what it asks the owner while it waits,
// its PR and whether it has changes of its own. pending is the approval it waits on, if any.
export function childWork(child: Thread, pending?: Pending): { step: string; question: string; pr: PR | null; ownChanges: boolean } {
  return { step: child.state === 'working' ? child.detail : '', question: child.state === 'waiting' ? childQuestion(child, pending) : '', pr: child.pr, ownChanges: child.worktree !== '' }
}

// childQuestion is what a waiting child asks, from its approval, since the state's detail can lag behind: a tool
// approval as the sidebar names it, a question or a plan by its first line. With no approval it is the reply that
// ended in a question, which the detail holds.
function childQuestion(child: Thread, pending: Pending | undefined): string {
  if (!pending) return child.detail
  if (pending.kind === 'tool') return approvalLine(pending)
  return pending.summary || child.detail
}

// VS_CODE_APP is the config's name for VS Code, the editor_app it opens folders with by default.
export const VS_CODE_APP = 'Visual Studio Code'

// editorLabel names the editor row: the editor by its short name, or just "editor" while the card does not know which.
export function editorLabel(editor: string): string {
  return `Open in ${editor === VS_CODE_APP ? 'VS Code' : editor || 'editor'}`
}

// changesTip explains the changes row's numbers, which leave out files git does not track yet.
export function changesTip(base: string): string {
  return `Lines this branch changes against ${base}, committed or not. New files count once they are added.`
}

// lineageLabel heads the lineage: how many of the thread's delegated children wait on the owner, and how many children
// and subagents work now, each only when there are any. A subagent never waits on the owner.
export function lineageLabel(f: CardFacts): string {
  const waiting = f.children.filter((c) => c.state === 'waiting').length
  const running = f.children.filter((c) => c.state === 'working').length + f.agents.filter((a) => a.state === 'running').length
  return ['Lineage', waiting > 0 && `${waiting} waiting`, running > 0 && `${running} running`].filter(Boolean).join(' · ')
}

// sideChatsHeading heads the thread's side chats: how many of them work now, if any.
function sideChatsHeading(sideChats: Thread[]): string {
  const running = sideChats.filter((s) => s.state === 'working').length
  return running > 0 ? `Side chats · ${running} running` : 'Side chats'
}

// cardPlacement floats the card over the chat while the chat keeps room to read beside it, and else leaves it to a
// popover under its top-bar button.
export function cardPlacement(chatWidth: number, height: number): 'inline' | 'popover' {
  const left = chatWidth - CARD_ROOM - 2 * CHAT_LANE_PAD
  return left >= MIN_CHAT_WIDTH && height >= MIN_HEIGHT ? 'inline' : 'popover'
}

// serverProcess is the program a server runs, the first word of its command.
function serverProcess(command: string): string {
  return folderName(command.trim().split(/\s+/)[0] ?? '')
}

// serverMeta is the line under a server's address: who started it, its program, and how long it has run, age, when
// known.
export function serverMeta(command: string, age: string): string {
  return ['Agent', serverProcess(command), age].filter(Boolean).join(' · ')
}
