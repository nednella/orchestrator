import { Fragment } from 'react'
import type { Limits } from '../types'
import { providerColor, usageRows } from '../usage'
import { ProviderMark } from './ProviderMark'
import { UsageLimitCard } from './UsageLimitCard'

type ProviderLimitsProps = { limits: Limits; now: number }

// ProviderLimits is one provider's block of the Usage modal: its mark and name, then a card per plan window, under the
// models it is for.
export function ProviderLimits({ limits, now }: ProviderLimitsProps) {
  const rows = usageRows(limits, now)
  return (
    <section className="flex flex-col gap-2" aria-label={`${limits.providerLabel} plan limits`}>
      <h3 className="flex items-center gap-2 text-body font-medium text-ink">
        <ProviderMark provider={limits.provider} />
        {limits.providerLabel}
      </h3>
      {rows.length > 0 && (
        <ul className="flex flex-col gap-2">
          {rows.map((row, i) => (
            <Fragment key={i}>
              {row.group !== '' && row.group !== rows[i - 1]?.group && <li className="text-small text-soft">{row.group}</li>}
              <UsageLimitCard row={row} color={providerColor(limits.provider)} />
            </Fragment>
          ))}
        </ul>
      )}
      {limits.unsupported && <p className="text-small text-dim">This {limits.providerLabel} does not report plan limits. The windows show what its latest turn said.</p>}
      {limits.error && (
        <p className="text-small text-danger" title={limits.error}>
          Could not read plan limits.
        </p>
      )}
      {rows.length === 0 && !limits.error && <p className="text-small text-dim">{limits.at > 0 ? `${limits.providerLabel} gave no plan limits.` : 'No plan limits yet. Refresh to read them.'}</p>}
    </section>
  )
}
