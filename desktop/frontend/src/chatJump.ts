import type { TimelineItem } from './chatTimeline'

// ChatJump asks the chat of thread to show a row of its child: the approval the child waits on (ask), or its latest card
// (card).
export type ChatJump = { thread: string; child: string; to: 'ask' | 'card' }

// jumpIndex is the index of the row in items that a jump to the child shows, -1 when the chat has none. The latest card
// is the child's last result, else the card its delegation made.
export function jumpIndex(items: TimelineItem[], child: string, to: ChatJump['to']): number {
  if (to === 'ask') return items.findIndex((i) => i.kind === 'childAsk' && i.child === child)
  const result = items.findLastIndex((i) => i.kind === 'childResult' && i.child === child)
  return result >= 0 ? result : items.findIndex((i) => i.kind === 'child' && i.child === child)
}
