import type { ReactNode } from 'react'

type ChatShimmerProps = { text: ReactNode; lines?: 3 | 4 }

const clamp = { 3: 'line-clamp-3', 4: 'line-clamp-4' }

// ChatShimmer is text with a bright band that sweeps over it, for what Claude is doing now. A copy of the text in the
// full text colour sits over it and shows only through the band, so the text itself never moves.
export function ChatShimmer({ text, lines = 4 }: ChatShimmerProps) {
  return (
    <span className="chat-shimmer">
      <span className={clamp[lines]}>{text}</span>
      <span className="chat-shimmer-band" aria-hidden>
        <span className={`chat-shimmer-copy ${clamp[lines]}`}>{text}</span>
      </span>
    </span>
  )
}
