import { Search } from 'lucide-react'
import { useEffect } from 'react'
import type { KeyboardEvent, RefObject } from 'react'
import { JUMP_KEYS } from '../modelJump'
import { FAVORITES } from '../modelMenu'
import type { ModelTab } from '../modelMenu'
import type { Model } from '../types'
import { ModelListRow, modelOptionId } from './ModelListRow'

type ModelChoicesProps = {
  tab: ModelTab
  query: string
  list: Model[]
  // The line that stands in for an empty list.
  empty: string
  highlighted: string
  selected: string
  favorites: string[]
  namesAgent: boolean
  off: string
  searchRef: RefObject<HTMLInputElement>
  onQuery(query: string): void
  onHighlight(id: string): void
  onPick(id: string): void
  onStar(id: string): void
  // onKey is the search field's keys that leave the list: Left, Right and Enter.
  onKey(e: KeyboardEvent<HTMLInputElement>): void
}

function showRow(id: string) {
  document.getElementById(modelOptionId(id))?.scrollIntoView({ block: 'nearest' })
}

export function ModelChoices({ tab, query, list, empty, highlighted, selected, favorites, namesAgent, off, searchRef, onQuery, onHighlight, onPick, onStar, onKey }: ModelChoicesProps) {
  // Not at each change of the highlight: the pointer moves it too, and the list must not move under the pointer.
  useEffect(() => showRow(highlighted), [tab, query])

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      const i = list.findIndex((m) => m.id === highlighted) + (e.key === 'ArrowDown' ? 1 : -1)
      const next = list[Math.max(0, Math.min(i, list.length - 1))]?.id ?? ''
      onHighlight(next)
      showRow(next)
      return
    }
    if (e.key === 'Enter' && highlighted && !off) {
      e.preventDefault()
      onPick(highlighted)
      return
    }
    onKey(e)
  }

  return (
    <div className="flex min-h-0 min-w-0 flex-1 flex-col">
      <div className="flex-none px-3 pt-2.5">
        <label className="flex h-8 items-center gap-2 border-b border-line pb-1.5 text-body">
          <span className="flex text-dim">
            <Search size={14} aria-hidden="true" />
          </span>
          <input
            ref={searchRef}
            autoFocus
            role="combobox"
            aria-expanded="true"
            aria-controls="model-options"
            aria-activedescendant={highlighted ? modelOptionId(highlighted) : undefined}
            aria-label="Search models"
            placeholder="Search models..."
            value={query}
            spellCheck={false}
            className="min-w-0 flex-1 bg-transparent outline-none placeholder:text-dim"
            onChange={(e) => onQuery(e.target.value)}
            onKeyDown={onKeyDown}
          />
        </label>
      </div>
      <div id="model-options" role="listbox" aria-label="Models" className="flex min-h-0 flex-1 flex-col gap-0.5 overflow-y-auto px-2 pt-2.5 pb-1.5">
        {list.map((model, i) => (
          <ModelListRow
            key={model.id}
            model={model}
            highlighted={model.id === highlighted}
            selected={model.id === selected}
            favorite={favorites.includes(model.id)}
            namesAgent={namesAgent}
            starOnHover={tab === FAVORITES && query === ''}
            jump={off || i >= JUMP_KEYS ? null : i + 1}
            off={off}
            onPick={() => onPick(model.id)}
            onStar={() => onStar(model.id)}
            onHover={() => onHighlight(model.id)}
          />
        ))}
        {list.length === 0 && <p className="px-2 py-1.5 text-small text-dim">{empty}</p>}
      </div>
    </div>
  )
}
