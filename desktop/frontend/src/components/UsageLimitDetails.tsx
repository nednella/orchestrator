import { Fragment, useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { upcomingTime } from '../messageTime'
import type { LimitRow } from '../usage'
import { ProviderMark } from './ProviderMark'

// anchor is the bar's box: the card stands above its middle, or below it when there is no room.
type UsageLimitDetailsProps = { id: string; provider: string; providerLabel: string; row: LimitRow; now: number; anchor: DOMRect }

const GAP = 6
const MARGIN = 8

export function UsageLimitDetails({ id, provider, providerLabel, row, now, anchor }: UsageLimitDetailsProps) {
  const card = useRef<HTMLDivElement>(null)
  const [place, setPlace] = useState<{ left: number; top: number } | null>(null)
  const lines = [{ label: 'Left', value: `${row.left}%` }]
  if (row.resetsIn) lines.push({ label: 'Resets', value: `${upcomingTime(row.resetsAt, now)} · in ${row.resetsIn}` })
  if (row.timeLeft !== null) lines.push({ label: 'Even pace', value: `${row.timeLeft}% left by now` })
  if (row.resetsIn && row.left < 100) lines.push({ label: 'Restores', value: `+${100 - row.left}%` })

  useLayoutEffect(() => {
    if (!card.current) return
    const { width, height } = card.current.getBoundingClientRect()
    const middle = anchor.left + anchor.width / 2 - width / 2
    const above = anchor.top - GAP - height
    setPlace({ left: Math.max(MARGIN, Math.min(middle, window.innerWidth - width - MARGIN)), top: above >= MARGIN ? above : anchor.bottom + GAP })
  }, [anchor])

  return createPortal(
    <div ref={card} id={id} role="tooltip" className="popup pointer-events-none z-[var(--z-tip)] flex w-72 max-w-[calc(100vw-1rem)] flex-col gap-2.5 p-4 text-small" style={place ?? { left: anchor.left, top: anchor.top, opacity: 0 }}>
      <p className="flex items-center gap-2 text-body font-medium text-ink">
        <ProviderMark provider={provider} size={16} />
        {providerLabel}
      </p>
      <dl className="grid grid-cols-[4.5rem_minmax(0,1fr)] gap-x-3 gap-y-1 border-t border-line pt-2.5">
        {lines.map((line) => (
          <Fragment key={line.label}>
            <dt className="text-soft">{line.label}</dt>
            <dd className="tabular-nums text-ink">{line.value}</dd>
          </Fragment>
        ))}
      </dl>
    </div>,
    document.body,
  )
}
