import { Brain } from 'lucide-react'
import { memo } from 'react'
import { ChatShimmer } from './ChatShimmer'
import { WorkingTime } from './WorkingTime'

type ChatThinkingRowProps = { label: string; since: number | null }

// ChatThinkingRow ends the turn that runs while no reply in it streams, so it sits just above the composer.
export const ChatThinkingRow = memo(function ChatThinkingRow({ label, since }: ChatThinkingRowProps) {
  return (
    <div className="flex min-w-0 items-start gap-2 py-1 text-small text-soft tabular-nums select-none">
      <span className="flex h-[1lh] flex-none items-center text-soft/70">
        <Brain size={12} strokeWidth={2} aria-hidden />
      </span>
      <ChatShimmer text={since === null ? label : <>{label} for <WorkingTime since={since} /></>} />
    </div>
  )
})
