import { memo } from 'react'
import { useOrchestratorSelector } from '../OrchestratorContext'
import { useLayout } from '../LayoutContext'
import { ChatToolRow } from './ChatToolRow'

// id is the evidence item the call filed. The call's own tool row shows while the thread's evidence does not hold the
// item, as when the owner deleted it from Media. An image opens in the viewer; a text card opens the Media tab, whose
// grid shows it whole.
type ChatMediaCardProps = { thread: string; id: string; call: string; tool: string; input: unknown; result: string | null; folder: string; onOpenImage(thread: string, id: string): void }

export const ChatMediaCard = memo(function ChatMediaCard({ thread, id, call, tool, input, result, folder, onOpenImage }: ChatMediaCardProps) {
  const layout = useLayout()
  const item = useOrchestratorSelector((s) => s.evidence[thread]?.find((e) => e.id === id))
  if (!item) return <ChatToolRow thread={thread} id={call} tool={tool} input={input} result={result} error={false} denied={false} running={false} folder={folder} />

  const image = item.kind === 'image'
  return (
    <button
      className="flex h-16 w-full max-w-105 min-w-0 items-center gap-3 rounded-xl bg-raised p-1.5 text-left shadow-[inset_0_0_0_1px_var(--border)] hover:bg-hover focus-visible:outline-2 focus-visible:outline-(--accent)"
      onClick={() => (image ? onOpenImage(thread, item.id) : layout.showPanelView('media'))}
    >
      {image ? (
        <img src={item.url} alt="" className="h-full w-20 flex-none rounded-lg bg-term object-cover" />
      ) : (
        <span className="mono line-clamp-3 h-full w-32 flex-none overflow-hidden rounded-lg bg-term px-1.5 py-1 text-label break-words whitespace-pre-wrap text-soft">{item.text}</span>
      )}
      <span className="flex min-w-0 flex-col gap-0.5">
        <span className="text-label text-dim">{image ? 'Screenshot' : 'Text'}</span>
        {item.caption && <span className="line-clamp-2 text-small text-ink">{item.caption}</span>}
      </span>
    </button>
  )
})
