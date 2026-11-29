import { thoughtParagraph } from './chatThought.ts'
import type { ToolCall, WorkStep } from './chatTimeline.ts'

export type Lead = Extract<WorkStep, { kind: 'note' | 'thought' }>

// A beat is one thought or note of a turn and the run of tool calls after it. Calls before the first one have no lead.
// key is the lead's key, or the first call's id. A thought with no text, as Claude logs without its thinking display,
// leads no beat.
export type Beat = { key: string; lead: Lead | null; calls: ToolCall[] }

export function workBeats(steps: WorkStep[]): Beat[] {
  const beats: Beat[] = []
  for (const s of steps) {
    if (s.kind === 'thought' && thoughtParagraph(s.text).text === '') continue
    if (s.kind !== 'call') beats.push({ key: s.key, lead: s, calls: [] })
    else if (beats.length > 0) beats[beats.length - 1].calls.push(s.call)
    else beats.push({ key: s.call.id, lead: null, calls: [s.call] })
  }
  return beats
}
