import { useId } from 'react'
import { providerColor } from '../usage'
import type { LimitRow } from '../usage'
import { UsageLimitDetails } from './UsageLimitDetails'
import { useHoverCard } from './useHoverCard'

type UsageLimitBarProps = { provider: string; providerLabel: string; row: LimitRow; now: number }

// UsageLimitBar is what is left of a window as a bar, whose hatch is what the reset gives back and whose line is where an
// even pace would be. A bar with no room for the reset has it in a line below.
export function UsageLimitBar({ provider, providerLabel, row, now }: UsageLimitBarProps) {
  const card = useHoverCard(300)
  const cardId = useId()
  const color = providerColor(provider)
  const refill = row.resetsIn && `↻ ${row.resetsIn}`
  const summary = [`${row.label}: ${row.left}% left`, row.resetsIn && `resets in ${row.resetsIn}`, row.timeLeft !== null && `${row.timeLeft}% of the window left`].filter(Boolean).join(', ')
  return (
    <div className="@container/bar flex min-w-0 flex-col gap-1">
      <button
        type="button"
        aria-label={summary}
        aria-describedby={card.anchor ? cardId : undefined}
        className="relative h-5 w-full cursor-default overflow-hidden rounded-md bg-[var(--bg-segment)] @2xl/bar:h-8"
        {...card.hover}
        onFocus={(e) => e.currentTarget.matches(':focus-visible') && card.show(e.currentTarget)}
        onBlur={card.close}
      >
        <span className="absolute inset-y-0 left-0 rounded-md opacity-35" style={{ width: `${row.left}%`, backgroundColor: color }} />
        {row.resetsIn && <span className="usage-refill absolute inset-y-0 right-0 opacity-20" style={{ width: `${100 - row.left}%`, color }} />}
        {row.timeLeft !== null && (
          <span className="absolute inset-y-0 flex w-1.5 -translate-x-1/2 justify-center bg-app py-0.5" style={{ left: `clamp(3px, ${row.timeLeft}%, calc(100% - 3px))` }}>
            <span className="w-0.5 rounded-full bg-ink" />
          </span>
        )}
        {refill && (
          <span className={`absolute top-1/2 hidden max-w-[calc(50%-0.5rem)] -translate-y-1/2 truncate rounded-sm bg-app/85 px-1.5 py-0.5 text-label tabular-nums text-ink @2xl/bar:block ${row.timeLeft !== null && row.timeLeft > 50 ? 'left-2' : 'right-2'}`}>
            {refill}
          </span>
        )}
      </button>
      {refill && <span className="self-end text-label tabular-nums text-soft @2xl/bar:hidden">{refill}</span>}
      {card.anchor && <UsageLimitDetails id={cardId} provider={provider} providerLabel={providerLabel} row={row} now={now} anchor={card.anchor} />}
    </div>
  )
}
