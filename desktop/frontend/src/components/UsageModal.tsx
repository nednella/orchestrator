import { RefreshCw, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useOrchestrator } from '../OrchestratorContext'
import { keepFocusIn } from '../focusTrap'
import { spendSummary } from '../spend'
import { closeUsage, useUsageOpen } from '../usageOpen'
import { limitNotice } from '../usage'
import { useUsage } from '../useUsage'
import { ProviderLimits } from './ProviderLimits'
import { UsageNotices } from './UsageNotices'

const ICON_BUTTON = 'inline-flex h-[28px] w-[28px] items-center justify-center rounded-[8px] text-soft hover:bg-hover hover:text-ink disabled:opacity-60'

// UsageModal shows the plan limits, read again each time it opens, and what today cost.
export function UsageModal() {
  return useUsageOpen() ? <Usage /> : null
}

function Usage() {
  const { focus } = useOrchestrator('focus')
  const { providers, today, reading, failure, refresh } = useUsage()
  const dialog = useRef<HTMLDivElement>(null)
  const close = useRef<HTMLButtonElement>(null)
  const [now, setNow] = useState(Date.now)
  const focusRef = useRef(focus)
  focusRef.current = focus

  useEffect(() => {
    const tick = setInterval(() => setNow(Date.now()), 30_000)
    return () => clearInterval(tick)
  }, [])

  useEffect(() => {
    const opener = document.activeElement
    close.current?.focus()
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        e.stopImmediatePropagation()
        closeUsage()
      } else if (e.key === 'Tab') keepFocusIn(dialog.current, e)
    }
    window.addEventListener('keydown', onKey, true)
    return () => {
      window.removeEventListener('keydown', onKey, true)
      if (opener instanceof HTMLElement && opener.isConnected && opener !== document.body) opener.focus()
      else focusRef.current('thread')
    }
  }, [])

  const read = providers?.filter((limits) => limits.windows.length > 0) ?? []
  const notices = [...(providers ?? []).map((limits) => ({ text: limitNotice(limits), detail: limits.error })), { text: failure && 'Could not read plan limits.', detail: failure }].filter((notice) => notice.text)
  const spent = today ? `Today ${spendSummary(today)}` : ''

  return (
    <div className="confirm-back usage-back" onMouseDown={(e) => e.target === e.currentTarget && closeUsage()}>
      <div ref={dialog} className="usage-dialog" role="dialog" aria-modal="true" aria-label="Usage">
        <header className="flex min-h-12 flex-none items-center gap-3 border-b border-line pr-2 pl-5">
          <h2 className="text-body font-medium text-ink">Usage</h2>
          <span className="min-w-0 truncate text-small tabular-nums text-soft" title={spent}>
            {spent}
          </span>
          <div className="ml-auto flex flex-none items-center gap-1">
            <button className={ICON_BUTTON} aria-label="Refresh limits" title="Refresh limits" disabled={reading} onClick={() => void refresh()}>
              <RefreshCw size={16} aria-hidden="true" className={reading ? 'animate-spin' : undefined} />
            </button>
            <button ref={close} className={ICON_BUTTON} aria-label="Close" title="Close (Esc)" onClick={closeUsage}>
              <X size={16} aria-hidden="true" />
            </button>
          </div>
        </header>
        <div className="min-h-0 flex-1 overflow-y-auto">
          <div className="mx-auto flex w-full max-w-5xl flex-col gap-8 px-5 pt-6 pb-12 sm:px-6">
            {read.map((limits) => (
              <ProviderLimits key={limits.provider} limits={limits} now={now} />
            ))}
            {read.length === 0 && notices.length === 0 && <p className="text-body text-soft">{reading ? 'Reading plan limits…' : 'No plan limits yet. Refresh to read them.'}</p>}
            {notices.length > 0 && <UsageNotices notices={notices} />}
          </div>
        </div>
      </div>
    </div>
  )
}
