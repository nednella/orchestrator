import { useState } from 'react'
import type { DragEvent } from 'react'
import { useOrchestrator } from './OrchestratorContext'
import { pinDropOrder } from './pinOrder'
import type { Thread } from './types'

// PinDrop is where a dragged thread would land: a gap among the pinned threads, gap 0 above the first, or among the
// other live threads, which unpins it.
export type PinDrop = { gap: number } | 'active'

const sameDrop = (a: PinDrop | null, b: PinDrop) => (a === 'active' || b === 'active' ? a === b : a?.gap === b.gap)

// usePinDrag drags a sidebar thread into, inside and out of the pinned threads, pinned as the sidebar shows them. A
// sleeping thread dropped among them is pinned, which wakes it.
export function usePinDrag(pinned: Thread[]) {
  const a = useOrchestrator('pinThread', 'unpinThread', 'report')
  const [dragging, setDragging] = useState<Thread | null>(null)
  const [drop, setDrop] = useState<PinDrop | null>(null)

  const end = () => {
    setDragging(null)
    setDrop(null)
  }

  const over = (e: DragEvent, at: PinDrop) => {
    if (!dragging) return
    e.preventDefault()
    e.dataTransfer.dropEffect = 'move'
    if (!sameDrop(drop, at)) setDrop(at)
  }

  const land = (e: DragEvent) => {
    if (!dragging || !drop) return
    e.preventDefault()
    const thread = dragging
    const at = drop
    end()
    if (at === 'active') {
      if (thread.pin !== '') a.report(() => a.unpinThread(thread.id))
      return
    }
    const order = pinDropOrder(pinned, thread, at.gap)
    if (order !== null) a.report(() => a.pinThread(thread.id, order))
  }

  return {
    dragging,
    drop,
    // source makes the thread's row draggable.
    source: (thread: Thread) => ({
      draggable: true,
      onDragStart(e: DragEvent) {
        e.dataTransfer.effectAllowed = 'move'
        e.dataTransfer.setData('text/plain', thread.id)
        setDragging(thread)
      },
      onDragEnd: end,
    }),
    // pinnedRow takes a drop on the pinned thread at index: above it on its top half, below it on its bottom half.
    pinnedRow: (index: number) => ({
      onDragOver(e: DragEvent) {
        const box = e.currentTarget.getBoundingClientRect()
        over(e, { gap: e.clientY < box.top + box.height / 2 ? index : index + 1 })
      },
      onDrop: land,
    }),
    zone: (at: PinDrop) => ({ onDragOver: (e: DragEvent) => over(e, at), onDrop: land }),
  }
}
