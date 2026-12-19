import type { TimelineItem } from './chatTimeline'
import { descendantsOf } from './threads.ts'
import type { Evidence, Thread } from './types'

// ThreadMedia is one item a thread showed, with the thread that showed it.
export type ThreadMedia = Evidence & { thread: string }

// MediaGroup is what one thread of a family showed, in the order the Media view lists it.
export type MediaGroup = { thread: string; title: string; own: boolean; items: ThreadMedia[] }

// familyMedia is what the thread and each of its descendants showed, one group per thread that showed anything: the
// thread's own first, then its descendants' by their newest item, newest first unless oldestFirst. Each group's items
// are in the order the view lists them.
export function familyMedia(thread: Thread, threads: Thread[], evidence: Record<string, Evidence[]>, newestFirst: boolean): MediaGroup[] {
  const order = (a: { at: number }, b: { at: number }) => (newestFirst ? b.at - a.at : a.at - b.at)
  const groupOf = (t: Thread, own: boolean): MediaGroup => ({
    thread: t.id,
    title: t.title,
    own,
    items: (evidence[t.id] ?? []).map((e) => ({ ...e, thread: t.id })).sort(order),
  })
  const newest = (g: MediaGroup) => Math.max(...g.items.map((i) => i.at))
  const children = descendantsOf(thread.id, threads)
    .map((t) => groupOf(t, false))
    .filter((g) => g.items.length > 0)
    .sort((a, b) => (newestFirst ? newest(b) - newest(a) : newest(a) - newest(b)))
  const own = groupOf(thread, true)
  return own.items.length > 0 ? [own, ...children] : children
}

// turnMedia is what a child showed in the turn whose result came at until, after its result before that came at since.
export function turnMedia(items: Evidence[] | undefined, since: number, until: number): Evidence[] {
  return (items ?? []).filter((i) => i.at > since && i.at <= until).sort((a, b) => a.at - b.at)
}

// resultSince is when the child's result before the one at index came, 0 when it is the child's first.
export function resultSince(items: TimelineItem[], index: number): number {
  const at = items[index]
  if (at.kind !== 'childResult') return 0
  const { child } = at
  for (let i = index - 1; i >= 0; i--) {
    const item = items[i]
    if (item.kind === 'childResult' && item.child === child) return item.at
  }
  return 0
}
