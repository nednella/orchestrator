import { firstLine } from './chatTimeline.ts'
import type { ToolCall } from './chatTimeline.ts'

export type ToolIconName = 'terminal' | 'file' | 'compose' | 'search' | 'external' | 'agent' | 'check' | 'model' | 'more'
export type ToolSummary = { icon: ToolIconName; title: string; detail: string }
export type DiffLine = { sign: '+' | '−' | ' '; text: string }

export const resultLimit = 20
const detailLimit = 120

type Input = Record<string, unknown>

const asInput = (input: unknown): Input => (input && typeof input === 'object' ? (input as Input) : {})
const str = (v: unknown): string => (typeof v === 'string' ? v : '')
// A line break ends its line and starts no other.
const lines = (s: string): string[] => (s === '' ? [] : s.replace(/\n$/, '').split('\n'))

// relative is path inside folder, or path itself when it is not inside.
export function relative(path: string, folder: string): string {
  const base = folder.replace(/\/+$/, '')
  if (base === '' || !path.startsWith(`${base}/`)) return path
  return path.slice(base.length + 1)
}

// An edit of a call that changes more than one file names its own.
function edits(tool: string, input: Input): { path: string; old: string; next: string }[] {
  if (tool === 'Write') return [{ path: '', old: '', next: str(input.content) }]
  if (tool === 'MultiEdit') return (Array.isArray(input.edits) ? input.edits : []).map((e) => ({ path: str(asInput(e).file_path), old: str(asInput(e).old_string), next: str(asInput(e).new_string) }))
  return [{ path: '', old: str(input.old_string), next: str(input.new_string) }]
}

function clip(s: string, max: number): string {
  return s.length <= max ? s : `${s.slice(0, max - 1)}…`
}

// toolSummary is the one line a tool call shows: its icon, what it is and what it was for.
export function toolSummary(tool: string, input: unknown, folder: string): ToolSummary {
  const i = asInput(input)
  switch (tool) {
    case 'Bash':
      return { icon: 'terminal', title: str(i.description) || 'Run', detail: firstLine(str(i.command)) }
    case 'Read':
      return { icon: 'file', title: 'Read', detail: relative(str(i.file_path), folder) }
    case 'Edit':
    case 'MultiEdit':
    case 'Write': {
      const all = edits(tool, i)
      const added = all.reduce((n, e) => n + lines(e.next).length, 0)
      const removed = all.reduce((n, e) => n + lines(e.old).length, 0)
      return { icon: 'compose', title: tool, detail: `${relative(str(i.file_path), folder)} +${added} −${removed}${i.replace_all === true ? ' · all' : ''}` }
    }
    case 'Grep':
    case 'Glob':
      return { icon: 'search', title: tool, detail: str(i.pattern) }
    case 'WebFetch':
      return { icon: 'external', title: tool, detail: str(i.url) }
    case 'WebSearch':
      return { icon: 'search', title: tool, detail: str(i.query) }
    case 'Task':
    case 'Agent':
      return { icon: 'agent', title: tool, detail: str(i.description) }
    case 'TodoWrite': {
      const n = Array.isArray(i.todos) ? i.todos.length : 0
      return { icon: 'check', title: 'Todos', detail: `${n} ${n === 1 ? 'task' : 'tasks'}` }
    }
  }
  const mcp = /^mcp__(.+?)__(.+)$/.exec(tool)
  if (mcp) return { icon: 'model', title: `${mcp[1]} · ${mcp[2]}`, detail: '' }
  return { icon: 'more', title: tool, detail: clip(JSON.stringify(input ?? {}), detailLimit) }
}

type CallGroup = { verb: string; noun: string }
const ran: CallGroup = { verb: 'Ran', noun: 'command' }
const read: CallGroup = { verb: 'Read', noun: 'file' }
const edited: CallGroup = { verb: 'Edited', noun: 'file' }
const searched: CallGroup = { verb: 'Searched', noun: 'time' }
const groups: Record<string, CallGroup> = { Bash: ran, Read: read, Edit: edited, MultiEdit: edited, Write: edited, Grep: searched, Glob: searched, WebSearch: searched }

const count = (n: number, noun: string) => `${n} ${noun}${n === 1 ? '' : 's'}`

// callsLabel is the one line a run of tool calls shows: a lone call's own summary, else how many of each kind it made,
// in the order they came. Reads and edits count the files they touched.
export function callsLabel(calls: ToolCall[], folder: string): string {
  if (calls.length === 1) {
    const { icon, title, detail } = toolSummary(calls[0].tool, calls[0].input, folder)
    if (calls[0].tool === 'Bash') return str(asInput(calls[0].input).description) || detail || title
    return icon === 'more' || detail === '' ? title : `${title} ${detail}`
  }
  const kinds = new Map<CallGroup | null, Set<string>>()
  for (const c of calls) {
    const group = groups[c.tool] ?? null
    const key = group === read || group === edited ? str(asInput(c.input).file_path) : c.id
    kinds.set(group, (kinds.get(group) ?? new Set<string>()).add(key))
  }
  return [...kinds].map(([g, keys]) => (g ? `${g.verb} ${count(keys.size, g.noun)}` : count(keys.size, 'other call'))).join(' · ')
}

// callsState is whether a run of calls still works, which only a turn that runs can, and whether one failed or was denied.
export function callsState(calls: ToolCall[], running: boolean): { running: boolean; failed: boolean } {
  return { running: running && calls.some((c) => c.result === null), failed: calls.some((c) => c.error || c.answer === 'deny') }
}

// toolBody is what an opened call shows of its input: the lines an edit changes, or else the text.
export function toolBody(tool: string, input: unknown): { diff: DiffLine[] } | { text: string } {
  const i = asInput(input)
  if (tool === 'Edit' || tool === 'MultiEdit' || tool === 'Write') {
    const all = edits(tool, i)
    const diff = all.flatMap((e, n): DiffLine[] => {
      const heading = e.path !== (all[n - 1]?.path ?? '') ? e.path : n > 0 ? '…' : ''
      return [
        ...lines(heading).map((text) => ({ sign: ' ' as const, text })),
        ...lines(e.old).map((text) => ({ sign: '−' as const, text })),
        ...lines(e.next).map((text) => ({ sign: '+' as const, text })),
      ]
    })
    return { diff }
  }
  if (tool === 'Bash' && typeof i.command === 'string') return { text: i.command }
  return { text: JSON.stringify(input ?? {}, null, 2) }
}

// resultLines clips a result to its first lines, and says how many it has.
export function resultLines(text: string, all: boolean): { shown: string; total: number } {
  const rows = text.split('\n')
  return { shown: all ? text : rows.slice(0, resultLimit).join('\n'), total: rows.length }
}

// formatWorked is how long a turn has worked. A finished turn's time is precise: below a second in ms, below ten seconds
// to a tenth.
export function formatWorked(ms: number, finished = false): string {
  const span = Math.max(0, ms)
  if (finished && span < 1000) return `${Math.floor(span)}ms`
  if (finished && span < 10_000) return `${(Math.floor(span / 100) / 10).toFixed(1)}s`
  const seconds = Math.floor(span / 1000)
  const parts = [
    [Math.floor(seconds / 3600), 'h'],
    [Math.floor(seconds / 60) % 60, 'm'],
    [seconds % 60, 's'],
  ] as const
  return parts.filter(([n]) => n > 0).map(([n, unit]) => `${n}${unit}`).join(' ') || '0s'
}
