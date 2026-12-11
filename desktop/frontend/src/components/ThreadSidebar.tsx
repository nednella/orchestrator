import { ChevronDown, Search, SquarePen } from 'lucide-react'
import { useMemo, useRef, useState } from 'react'
import type { KeyboardEvent } from 'react'
import { useOrchestrator } from '../OrchestratorContext'
import { useLayout } from '../LayoutContext'
import { readStored, writeStored } from '../storage'
import { isPinned, matchesThread, sleepingOpenKey, sortThreads, splitSleeping } from '../threads'
import type { Thread } from '../types'
import { useFocusRequest } from '../useFocusRequest'
import { useListNav } from '../useListNav'
import { usePinDrag } from '../usePinDrag'
import { useScrollCursorIntoView } from '../useScrollCursorIntoView'
import { Collapse } from './Collapse'
import { SectionHeader } from './SectionHeader'
import { SidebarDropLabel } from './SidebarDropLabel'
import { ThreadRow } from './ThreadRow'

// A request, from the keyboard, that the row of thread id opens its menu; n counts the requests.
export type MenuRequest = { id: string; n: number }

const SLEEPING_FIRST = 10
const SLEEPING_PAGE = 25

export function ThreadSidebar() {
  const { project, projectThreads, threadTree, selectedId, select, focus, setComposerMode } = useOrchestrator('project', 'projectThreads', 'threadTree', 'selectedId', 'select', 'focus', 'setComposerMode')
  const { widths, focusChat, showHome, focusPanel } = useLayout()
  const panel = useRef<HTMLElement>(null)
  const list = useRef<HTMLDivElement>(null)
  const search = useRef<HTMLInputElement>(null)
  const [query, setQuery] = useState('')
  const [menuRequest, setMenuRequest] = useState<MenuRequest | null>(null)
  const [sleepingToggled, setSleepingToggled] = useState<Record<string, boolean>>({})
  const [sleepingLimit, setSleepingLimit] = useState(SLEEPING_FIRST)

  useFocusRequest('sidebar', panel)
  useFocusRequest('thread-search', search)

  // A selected child is not in the list, so its top-level thread's row keeps the owner's place.
  const selectedRow = threadTree.top.get(selectedId ?? '')?.id
  const threads = useMemo(() => sortThreads(projectThreads.filter((s) => matchesThread(s, query)), threadTree), [projectThreads, threadTree, query])
  const { live, sleeping } = useMemo(() => splitSleeping(threads, threadTree), [threads, threadTree])
  const pinned = useMemo(() => live.filter(isPinned), [live])
  const active = useMemo(() => live.filter((s) => !isPinned(s)), [live])
  const drag = usePinDrag(pinned)

  // A search shows every sleeping thread it matches, whatever the section's state.
  const searching = query.trim() !== ''
  const projectName = project?.name ?? ''
  const sleepingOpen = sleepingToggled[projectName] ?? readStored(sleepingOpenKey(projectName), true)
  const showSleeping = sleepingOpen || searching
  const sleepingRows = searching ? sleeping : sleeping.slice(0, sleepingLimit)
  const hiddenSleeping = sleeping.length - sleepingRows.length
  const rows = showSleeping ? [...live, ...sleepingRows] : live

  const toggleSleeping = () => {
    writeStored(sleepingOpenKey(projectName), !sleepingOpen)
    setSleepingToggled({ ...sleepingToggled, [projectName]: !sleepingOpen })
  }

  // select comes last, so the focus it asks for in the composer is the one that counts.
  const openThread = (id: string) => {
    focusPanel('centre')
    select(id)
  }

  const nav = useListNav(
    rows.map((s) => s.id),
    {
      onEnter(index) {
        openThread(rows[index].id)
      },
    },
  )

  useScrollCursorIntoView(list, nav.cursorKey)

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === 'Escape') {
      e.preventDefault()
      focusChat()
      return
    }
    const id = nav.cursorKey
    if ((e.key === 'ContextMenu' || (e.shiftKey && e.key === 'F10')) && id) {
      e.preventDefault()
      setMenuRequest((last) => ({ id, n: (last?.n ?? 0) + 1 }))
      return
    }
    if (nav.handle(e)) e.preventDefault()
  }

  const newThread = () => {
    showHome()
    setComposerMode('thread')
    focus('composer')
  }

  const onSearchKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Escape') {
      e.stopPropagation()
      setQuery('')
      e.currentTarget.blur()
      focusChat()
      return
    }
    if (e.key !== 'Enter') return
    const first = threads.find((s) => s.state !== 'settled')
    if (!first) return
    openThread(first.id)
  }

  // A search shows the matches only, so a drop could not say where among all the pinned threads it goes.
  const source = (s: Thread) => (searching ? {} : drag.source(s))
  const threadRow = (s: Thread) => (
    <ThreadRow thread={s} needs={threadTree.attention.get(s.id)} childrenWorking={threadTree.working.get(s.id) ?? 0} selected={s.id === selectedRow} cursor={nav.cursorKey === s.id} menuRequest={menuRequest?.id === s.id ? menuRequest.n : 0} />
  )
  const gap = drag.drop !== null && drag.drop !== 'active' ? drag.drop.gap : -1
  const dropLine = (i: number) => {
    if (gap === i) return 'pin-drop-before'
    if (gap === i + 1 && i === pinned.length - 1) return 'pin-drop-after'
    return ''
  }
  const unpins = drag.drop === 'active' && drag.dragging?.pin !== ''

  return (
    <aside
      ref={panel}
      data-panel="sidebar"
      tabIndex={-1}
      className="panel flex min-h-0 flex-none flex-col overflow-hidden"
      style={{ width: `${widths.sidebar}rem` }}
      onKeyDown={onKeyDown}
      onFocus={(e) => {
        if (e.target === e.currentTarget && selectedRow) nav.setCursorKey(selectedRow)
      }}
    >
      <div className="flex flex-none items-center gap-1.5 px-1.5 pt-2 pb-2.5">
        <label className="thread-search flex h-[1.875rem] min-w-0 flex-1 cursor-text items-center gap-2 rounded-lg px-2.5 text-dim">
          <Search size={14} aria-hidden="true" />
          <input
            ref={search}
            value={query}
            placeholder="Search threads"
            aria-label="Search threads"
            className="min-w-0 flex-1 bg-transparent text-ink outline-none"
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={onSearchKeyDown}
          />
        </label>
        <button className="btn btn-ghost h-[1.875rem] w-[1.875rem] justify-center border-line px-0 hover:text-ink" title="New thread" aria-label="New thread" onClick={newThread}>
          <SquarePen size={14} aria-hidden="true" />
        </button>
      </div>
      <div ref={list} className="isolate flex min-h-0 flex-1 flex-col gap-0.5 overflow-y-auto pb-1">
        {drag.dragging && <SidebarDropLabel name="Pinned" target={gap === 0 && pinned.length === 0} {...drag.zone({ gap: 0 })} />}
        {pinned.map((s, i) => (
          <div key={s.id} className={`relative ${dropLine(i)}`} {...source(s)} {...drag.pinnedRow(i)}>
            {threadRow(s)}
          </div>
        ))}
        {drag.dragging && <SidebarDropLabel name="Active" target={unpins} {...drag.zone('active')} />}
        {!drag.dragging && pinned.length > 0 && active.length > 0 && <div role="separator" className="mx-3.5 my-1 h-px flex-none bg-line" />}
        {active.map((s) => (
          <div key={s.id} {...source(s)} {...drag.zone('active')}>
            {threadRow(s)}
          </div>
        ))}
        {sleeping.length > 0 && (
          <div className="mt-auto pt-2">
            <SectionHeader name="Sleeping" count={sleeping.length} open={showSleeping} locked={searching} onToggle={toggleSleeping} />
            <Collapse open={showSleeping}>
              <div className="flex flex-col gap-0.5">
                {sleepingRows.map((s) => (
                  <div key={s.id} {...source(s)}>
                    {threadRow(s)}
                  </div>
                ))}
                {hiddenSleeping > 0 && (
                  <button className="flex h-8 w-full items-center gap-2 px-3.5 text-left text-small text-dim hover:bg-hover hover:text-ink" onClick={() => setSleepingLimit(sleepingLimit + SLEEPING_PAGE)}>
                    <ChevronDown size={14} aria-hidden="true" />
                    Show {Math.min(hiddenSleeping, SLEEPING_PAGE)} more
                  </button>
                )}
              </div>
            </Collapse>
          </div>
        )}
        {threads.length === 0 && <p className="px-4 py-4 text-small text-dim">{searching ? 'No thread matches.' : 'No threads'}</p>}
      </div>
    </aside>
  )
}
