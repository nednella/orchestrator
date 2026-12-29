import type { Limits } from '../types'
import { usageRows } from '../usage'
import { ProviderMark } from './ProviderMark'
import { UsageLimitCard } from './UsageLimitCard'

type ProviderLimitsProps = { limits: Limits; now: number }

// ProviderLimits is one provider's block of the Usage modal: its mark and name, then a card per plan window.
export function ProviderLimits({ limits, now }: ProviderLimitsProps) {
  return (
    <section className="flex flex-col gap-3" aria-label={`${limits.providerLabel} plan limits`}>
      <h3 className="flex items-center gap-2 text-body font-medium text-ink">
        <span className="inline-flex size-5 items-center justify-center">
          <ProviderMark provider={limits.provider} size={16} />
        </span>
        {limits.providerLabel}
      </h3>
      {usageRows(limits, now).map((row) => (
        <UsageLimitCard key={row.label} provider={limits.provider} providerLabel={limits.providerLabel} row={row} now={now} />
      ))}
    </section>
  )
}
