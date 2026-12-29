import { Gauge, TrendingDown, TrendingUp } from 'lucide-react'
import type { LimitRow, Pace } from '../usage'
import { UsageLimitBar } from './UsageLimitBar'

type UsageLimitCardProps = { provider: string; providerLabel: string; row: LimitRow; now: number }

const PACE: Record<Pace, { label: string; Icon: typeof Gauge }> = {
  ahead: { label: 'Ahead of pace: spending faster than the window elapses', Icon: TrendingUp },
  on: { label: 'On pace with the window', Icon: Gauge },
  under: { label: 'Under pace: headroom left for the rest of the window', Icon: TrendingDown },
}

export function UsageLimitCard({ provider, providerLabel, row, now }: UsageLimitCardProps) {
  const pace = row.pace && PACE[row.pace]
  return (
    <div className="grid items-center gap-x-6 gap-y-3 rounded-lg border border-[var(--border-card-section)] p-4 md:grid-cols-[11rem_minmax(0,1fr)]">
      <div className="flex flex-col gap-1">
        <span className="text-body font-medium text-ink">{row.label}</span>
        <span className="flex items-baseline gap-2">
          <span className="text-3xl font-semibold tabular-nums text-ink">{row.left}%</span>
          <span className="inline-flex items-center gap-2 text-body text-soft">
            left
            {pace && (
              <span role="img" aria-label={pace.label} title={pace.label} className="inline-flex">
                <pace.Icon size={14} aria-hidden="true" />
              </span>
            )}
          </span>
        </span>
      </div>
      <UsageLimitBar provider={provider} providerLabel={providerLabel} row={row} now={now} />
    </div>
  )
}
