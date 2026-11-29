import { memo, useState } from 'react'
import { isOpened, setOpened } from '../chatOpen'
import { thoughtParagraph, thoughtParagraphs } from '../chatThought'
import { ChatShimmer } from './ChatShimmer'

type ChatThoughtRowProps = { thread: string; id: string; text: string; live: boolean }

// ChatThoughtRow is one thinking block of a turn: its first paragraph, shimmering while it streams, and the whole
// block once opened.
export const ChatThoughtRow = memo(function ChatThoughtRow({ thread, id, text, live }: ChatThoughtRowProps) {
  const [open, setOpen] = useState(() => isOpened(thread, id))
  const first = thoughtParagraph(text)
  if (!first.text) return null
  if (live) return <div className="text-small text-soft select-none"><ChatShimmer text={first.text} lines={3} /></div>
  return (
    <button
      className="block w-full min-w-0 text-left text-small text-soft hover:text-ink"
      aria-expanded={open}
      onClick={() => {
        setOpened(thread, id, !open)
        setOpen(!open)
      }}
    >
      {open ? (
        <span className="flex flex-col gap-1.5 select-text">
          {thoughtParagraphs(text).map((p, i) => (
            <span key={i}>{p}</span>
          ))}
        </span>
      ) : (
        <span className="line-clamp-3">
          {first.text}
          {first.more && ' …'}
        </span>
      )}
    </button>
  )
})
