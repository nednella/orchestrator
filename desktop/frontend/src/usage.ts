import type { Limits } from './types'

// LimitRow is a plan window as the Usage modal shows it: the models it is for, '' when for all, the whole percent left and how long until it resets, '' when
// the agent does not say or the time has passed.
export type LimitRow = { group: string; label: string; left: number; resetsIn: string }

// usageRows are the limits' windows at now, unix ms, in the order Go gives them.
export function usageRows(l: Limits, now: number): LimitRow[] {
  return l.windows.map((w) => ({ group: w.group, label: w.label, left: Math.round(Math.min(100, Math.max(0, w.left))), resetsIn: w.resetsAt > 0 ? resetsIn(w.resetsAt - now) : '' }))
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
