import { Check } from 'lucide-react'
import type { KeyboardEvent } from 'react'
import { modelName } from '../model'
import { reasoningChosen, reasoningLevels } from '../modelMenu'
import type { Agent } from '../types'
import { moveFocus } from './moveFocus'

type ModelReasoningProps = {
  agent: Agent | undefined
  model: string
  effort: string
  defaultEffort: string
  // Whether to offer '', the level the agent picks itself, for when the app does not know which one that is.
  offersDefault: boolean
  disabled: boolean
  onPick(effort: string): void
  onBack(): void
}

// The first level whose name starts with the typed letter, after the focused one.
function levelStarting(e: KeyboardEvent<HTMLElement>): HTMLElement | undefined {
  if (e.key.length !== 1 || e.key.trim() === '' || e.ctrlKey || e.altKey || e.metaKey) return undefined
  const rows = [...e.currentTarget.querySelectorAll<HTMLElement>('[data-effort-level]:not(:disabled)')]
  const i = rows.indexOf(document.activeElement as HTMLElement)
  return [...rows.slice(i + 1), ...rows.slice(0, i + 1)].find((row) => row.dataset.effortLevel?.toLowerCase().startsWith(e.key.toLowerCase()))
}

export function ModelReasoning({ agent, model, effort, defaultEffort, offersDefault, disabled, onPick, onBack }: ModelReasoningProps) {
  const takes = reasoningLevels(agent, model)
  const levels = offersDefault && takes.length > 0 ? [{ id: '', label: 'Default' }, ...takes] : takes
  const chosen = reasoningChosen(effort)
  const tagged = (id: string) => id !== '' && id === defaultEffort
  const onKeyDown = (e: KeyboardEvent<HTMLElement>) => {
    if (e.key === 'ArrowLeft') {
      e.preventDefault()
      onBack()
    } else if (!moveFocus(e, '[data-effort-level]')) levelStarting(e)?.focus()
  }
  return (
    <div className="flex min-h-0 w-48 flex-none flex-col border-l border-line max-sm:w-full max-sm:flex-1 max-sm:border-t max-sm:border-l-0">
      <div className="flex-none px-3 pt-2.5">
        <div className="flex h-8 items-center gap-2 border-b border-line pb-1.5 text-body">
          <span className="text-soft">Reasoning</span>
          <span className="ml-auto min-w-0 truncate text-label text-soft">{modelName(agent, model)}</span>
        </div>
      </div>
      <div role="radiogroup" aria-label="Reasoning" className="flex min-h-0 flex-1 flex-col gap-0.5 overflow-y-auto px-2 pt-2.5 pb-1.5" onKeyDown={onKeyDown}>
        {levels.length === 0 && agent && agent.models.length > 0 && <p className="px-2 py-1.5 text-small text-dim">This model has no levels</p>}
        {levels.map(({ id, label }) => (
          <button
            key={id}
            role="radio"
            aria-checked={id === chosen}
            data-effort-level={label}
            tabIndex={id === chosen ? 0 : -1}
            disabled={disabled}
            className="flex h-8 w-full flex-none items-center gap-2 rounded-md px-2 text-left text-body hover:bg-[var(--bg-row-hover)] focus-visible:bg-[var(--bg-row-hover)] focus-visible:outline-none disabled:cursor-not-allowed disabled:opacity-64"
            onClick={() => onPick(id)}
          >
            <span className="min-w-0 flex-1 truncate">{label}</span>
            {id === chosen ? (
              <>
                {tagged(id) && <span className="sr-only">Default</span>}
                <Check size={13} aria-hidden="true" />
              </>
            ) : (
              tagged(id) && <span className="text-label text-dim">Default</span>
            )}
          </button>
        ))}
      </div>
    </div>
  )
}
