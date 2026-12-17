import { Search } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useOrchestrator } from '../OrchestratorContext'
import { formatShortcut, LIST_KEYS, useActions } from '../actions'
import { CLOSE_TERMINAL_KEY, NEW_TERMINAL_IN_TERMINAL_KEY, SPLIT_STACKED_KEY, SPLIT_TERMINAL_KEY } from '../actions/shell'
import type { Action } from '../actions'
import { Keycap } from './Keycap'
import { Overlay } from './Overlay'

type Row = { id: string; label: string; keys?: string }
type Group = { title: string; ids: string[]; extra?: Row[] }

const GROUPS: Group[] = [
  { title: 'Threads', ids: ['new-thread', 'new-chat', 'next-attention', 'previous-thread', 'next-thread', 'detach-thread'] },
  { title: 'Navigate', ids: ['toggle-sidebar', 'toggle-right', 'search-threads', 'shortcuts'] },
  { title: 'Issues', ids: ['refresh-issues'], extra: [{ id: 'alt-click', label: 'Start without leaving the issues', keys: '⌥ click' }] },
  { title: 'Views', ids: ['digest', 'view-previous', 'view-next', 'zoom-in', 'zoom-out', 'zoom-reset'] },
  {
    title: 'Terminal',
    ids: ['toggle-terminal', 'new-terminal'],
    extra: [
      { id: 'terminal-new', label: 'New terminal, with a terminal in focus', keys: formatShortcut(NEW_TERMINAL_IN_TERMINAL_KEY) },
      { id: 'terminal-side', label: 'Split terminal side by side, with a terminal in focus', keys: formatShortcut(SPLIT_TERMINAL_KEY) },
      { id: 'terminal-stacked', label: 'Split terminal stacked, with a terminal in focus', keys: formatShortcut(SPLIT_STACKED_KEY) },
      { id: 'terminal-close', label: 'Close terminal, with a terminal in focus', keys: formatShortcut(CLOSE_TERMINAL_KEY) },
      { id: 'shell-keys', label: 'Back to the chat', keys: 'Esc Esc' },
    ],
  },
  { title: 'In a list', ids: [], extra: LIST_KEYS.map((k) => ({ id: k.keys, label: k.summary, keys: k.keys })) },
]

const LEFT = ['Threads', 'Issues', 'In a list']
const RIGHT = ['Navigate', 'Views', 'Terminal']
const listed = new Set(GROUPS.flatMap((g) => g.ids))

function toRow(action: Action): Row {
  return { id: action.id, label: action.label, keys: action.shortcut ? formatShortcut(action.shortcut) : undefined }
}

const matches = (row: Row, query: string) => [row.label, row.keys].some((text) => text?.toLowerCase().includes(query))

type RowViewProps = { row: Row }

function RowView({ row }: RowViewProps) {
  return (
    <li className="flex min-h-8 items-center gap-3 rounded-lg px-2.5 py-1 hover:bg-(--bg-row-hover)">
      <span className="min-w-0 flex-1 text-[0.8125rem] leading-5 text-(--text-chip)">{row.label}</span>
      {row.keys && <Keycap>{row.keys}</Keycap>}
    </li>
  )
}

export function ShortcutsSheet() {
  const { overlay } = useOrchestrator('overlay')
  if (overlay !== 'shortcuts') return null
  return <ShortcutsSheetDialog />
}

function ShortcutsSheetDialog() {
  const { setOverlay } = useOrchestrator('setOverlay')
  const actions = useActions()
  const [query, setQuery] = useState('')

  const groups = useMemo(() => {
    const byId = new Map(actions.map((a) => [a.id, a]))
    const needle = query.trim().toLowerCase()
    const build = (group: Group) => {
      const rows = [
        ...group.ids.map((id) => byId.get(id)).filter((a): a is Action => Boolean(a && a.shortcut)).map(toRow),
        ...(group.extra ?? []),
      ]
      return { title: group.title, rows: needle ? rows.filter((r) => matches(r, needle)) : rows }
    }
    const all = GROUPS.map(build)
    const leftovers = actions.filter((a) => !listed.has(a.id) && a.shortcut).map(toRow)
    if (leftovers.length > 0) all.push({ title: 'More', rows: needle ? leftovers.filter((r) => matches(r, needle)) : leftovers })
    return all.filter((g) => g.rows.length > 0)
  }, [actions, query])

  const column = (titles: string[]) => groups.filter((g) => titles.includes(g.title) || (titles === RIGHT && g.title === 'More'))
  const blocks = (list: typeof groups) =>
    list.map((g) => (
      <section key={g.title} className="min-w-0">
        <h3 className="px-2.5 pb-1 text-small font-medium text-dim">{g.title}</h3>
        {g.title === 'Shell' && <p className="pb-1 text-small text-dim">A zsh in the project folder.</p>}
        <ul>
          {g.rows.map((row) => (
            <RowView key={row.id} row={row} />
          ))}
        </ul>
      </section>
    ))

  return (
    <Overlay size="wide" label="Keyboard shortcuts" onClose={() => setOverlay(null)}>
      <div className="flex flex-none items-center gap-3 border-b border-(--border-rule) px-4 py-3">
        <h2 className="flex-none text-title font-semibold">Shortcuts</h2>
        <label className="thread-search flex h-[1.875rem] min-w-0 flex-1 cursor-text items-center gap-2 rounded-lg px-2.5 text-dim">
          <Search size={14} aria-hidden="true" />
          <input
            autoFocus
            value={query}
            spellCheck={false}
            aria-label="Filter shortcuts"
            placeholder="Filter shortcuts and commands"
            className="min-w-0 flex-1 bg-transparent text-small text-ink outline-none"
            onChange={(e) => setQuery(e.target.value)}
          />
        </label>
        <Keycap>Esc</Keycap>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto px-3 py-3">
        {groups.length === 0 && <p className="py-8 text-center text-small text-soft">Nothing matches.</p>}
        <div className="grid grid-cols-1 items-start gap-x-6 gap-y-4 lg:grid-cols-2">
          <div className="flex min-w-0 flex-col gap-4">{blocks(column(LEFT))}</div>
          <div className="flex min-w-0 flex-col gap-4">{blocks(column(RIGHT))}</div>
        </div>
      </div>
    </Overlay>
  )
}
