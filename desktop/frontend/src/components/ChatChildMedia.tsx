import { useLayout } from '../LayoutContext'
import type { Evidence } from '../types'

// items are what the child showed in the turn whose result the card gives.
type ChatChildMediaProps = { child: string; items: Evidence[]; onOpenImage(thread: string, id: string): void }

const SHOWN = 6

const tile = 'h-14 flex-none overflow-hidden rounded-lg bg-term shadow-[inset_0_0_0_1px_var(--border)] hover:opacity-90 focus-visible:outline-2 focus-visible:outline-(--accent)'

// ChatChildMedia is what a child showed in the turn its result card gives: each image opens in the viewer, and a text
// card, or the rest past the first few, opens the Media view, which lists the child's media under the parent's.
export function ChatChildMedia({ child, items, onOpenImage }: ChatChildMediaProps) {
  const layout = useLayout()
  const more = items.length - SHOWN
  const openMedia = () => layout.showPanelView('media')
  return (
    <div className="flex flex-wrap gap-1.5" aria-label="Media from this turn">
      {items.slice(0, SHOWN).map((item) =>
        item.kind === 'image' ? (
          <button key={item.id} className={`${tile} w-20`} title={item.caption || 'Image'} onClick={() => onOpenImage(child, item.id)}>
            <img src={item.url} alt={item.caption || 'Image'} className="h-full w-full object-cover" />
          </button>
        ) : (
          <button key={item.id} className={`${tile} w-28 px-1.5 py-1 text-left`} title={item.caption || 'Text'} onClick={openMedia}>
            <span className="mono line-clamp-3 text-label break-words whitespace-pre-wrap text-soft">{item.text}</span>
          </button>
        ),
      )}
      {more > 0 && (
        <button className={`${tile} px-3 text-small text-soft`} title="Open Media" onClick={openMedia}>
          +{more}
        </button>
      )}
    </div>
  )
}
