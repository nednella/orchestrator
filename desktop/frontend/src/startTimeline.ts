import { buildTimeline } from './chatTimeline.ts'
import type { Timeline, TimelineItem } from './chatTimeline.ts'
import type { ChatEvent, Thread } from './types.ts'

type Starting = Pick<Thread, 'id' | 'createdAt' | 'start' | 'startError' | 'detail' | 'firstMessage' | 'firstFiles' | 'startQueue'>

// startTimeline is the chat of a thread whose agent has not started, as it will look once the agent has taken the
// message: the message sent, the turn running, and what the app sets up said quietly in the working row. Messages
// sent since wait queued. A start that failed or was cancelled ends the turn with the reason and a retry where the
// working row was, with no timer counting on; the messages stay as they were, for the retry to send.
export function startTimeline(thread: Starting): { timeline: Timeline; events: ChatEvent[] } {
  const events: ChatEvent[] = []
  if (thread.firstMessage || thread.firstFiles.length > 0) events.push({ seq: 1, at: thread.createdAt, kind: 'user', id: `${thread.id}/first`, text: thread.firstMessage, files: thread.firstFiles })
  thread.startQueue.forEach((text, i) => events.push({ seq: 2 + i, at: thread.createdAt, kind: 'queued', id: `${thread.id}/queued-${i}`, text }))
  const built = buildTimeline(events, {}, thread.id)
  const items: TimelineItem[] = built.items.filter((item) => item.kind !== 'thinking')
  if (thread.start === 'failed' || thread.start === 'cancelled') {
    // No turn runs, so no "Working for" timer counts on.
    items.splice(0, items.length, ...items.filter((item) => item.kind !== 'working'))
    items.push({ kind: 'startFailed', key: 'start-failed', text: thread.startError || 'The thread did not start', cancelled: thread.start === 'cancelled' })
    return { timeline: { ...built, items, turnOpen: false }, events }
  }
  items.push({ kind: 'thinking', key: 'thinking-start', label: thread.detail || 'Starting', since: null })
  return { timeline: { ...built, items, turnOpen: true }, events }
}
