import type { Limits } from './types'

// Pace compares what is used of a window with how much of its time has passed.
export type Pace = 'ahead' | 'on' | 'under'

// LimitRow is a plan window as the Usage modal shows it: its label, with the models it is for when not all, the whole
// percent left, how long until it resets, '' when the agent does not say or the time has passed, and when, unix ms.
// timeLeft is the whole percent of the window's time still to come, which an even pace would have left; it and pace are
// null for a window of unknown length or reset.
export type LimitRow = { label: string; left: number; resetsIn: string; resetsAt: number; timeLeft: number | null; pace: Pace | null }

// usageRows are the limits' windows at now, unix ms, in the order Go gives them.
export function usageRows(l: Limits, now: number): LimitRow[] {
  return l.windows.map((w) => {
    const left = Math.min(100, Math.max(0, w.left))
    const ahead = w.resetsAt - now
    const length = windowMinutes(w.name) * 60_000
    const timeLeft = w.resetsAt > 0 && length > 0 ? Math.min(100, Math.max(0, (ahead / length) * 100)) : null
    return {
      label: w.group ? `${w.label} · ${w.group}` : w.label,
      left: Math.round(left),
      resetsIn: w.resetsAt > 0 ? resetsIn(ahead) : '',
      resetsAt: w.resetsAt,
      timeLeft: timeLeft === null ? null : Math.round(timeLeft),
      pace: timeLeft === null ? null : paceOf(left, timeLeft),
    }
  })
}

// windowMinutes is the length of a window by its name, 0 when the name does not tell it. A limit of one model is weekly.
function windowMinutes(name: string): number {
  if (name === 'five_hour') return 5 * 60
  if (name === 'seven_day' || name.startsWith('model:')) return 7 * 24 * 60
  return name.startsWith('minutes:') ? Number(name.slice('minutes:'.length)) : 0
}

function paceOf(left: number, timeLeft: number): Pace {
  const gap = timeLeft - left
  if (gap > 5) return 'ahead'
  return gap < -5 ? 'under' : 'on'
}

// limitNotice is what the modal says of a provider beside its windows, '' for nothing. One that was never read has
// nothing to say yet.
export function limitNotice(l: Limits): string {
  if (l.error) return `${l.providerLabel}: Could not read plan limits.`
  if (l.unsupported) return `This ${l.providerLabel} does not report plan limits. The windows show what its latest turn said.`
  return l.at > 0 && l.windows.length === 0 ? `${l.providerLabel} gave no plan limits.` : ''
}

// providerColor is the colour token of a provider's mark and bars; a provider with no token of its own gets the neutral
// one.
export function providerColor(provider: string): string {
  return `var(--provider-${provider}, var(--provider-other))`
}

// providerInk is the colour of a line icon in an agent's colour, which must read at a small size.
export function providerInk(provider: string): string {
  return `var(--agent-${provider}, var(--provider-other))`
}

// liveColor is the colour of the dot beside what an agent does now. The neutral one does not look live, so an agent with
// no colour of its own gets Claude's orange.
export function liveColor(provider: string): string {
  return `var(--provider-${provider}, var(--claude-mark))`
}

// resetsIn is a span of ms in its two largest units, dropping a zero second one: "45m", "2h 5m", "3d 4h", "2d". A span
// under a minute is "1m"; one that is over is ''.
export function resetsIn(ms: number): string {
  if (ms <= 0) return ''
  const minutes = Math.max(1, Math.floor(ms / 60_000))
  if (minutes < 60) return `${minutes}m`
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return minutes % 60 ? `${hours}h ${minutes % 60}m` : `${hours}h`
  const days = Math.floor(hours / 24)
  return hours % 24 ? `${days}d ${hours % 24}h` : `${days}d`
}
