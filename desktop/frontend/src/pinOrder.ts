// A pin's order key is a fraction in base 26, written in the letters a to z after the point: "n" is about a half. Keys
// sort as plain strings, the smallest first, so a pin dropped between two others needs a new key only for itself. No key
// ends in "a", since none could then sort just before it.
const DIGITS = 'abcdefghijklmnopqrstuvwxyz'

const digit = (c: string) => DIGITS.indexOf(c)

// midpoint is a key between low and high, high '' when there is no bound above. It needs low < high.
function midpoint(low: string, high: string): string {
  if (high !== '') {
    let n = 0
    while ((low[n] ?? 'a') === high[n]) n++
    if (n > 0) return high.slice(0, n) + midpoint(low.slice(n), high.slice(n))
  }
  const lowDigit = low === '' ? 0 : digit(low[0])
  const highDigit = high === '' ? DIGITS.length : digit(high[0])
  if (highDigit - lowDigit > 1) return DIGITS[Math.round((lowDigit + highDigit) / 2)]
  if (high.length > 1) return high[0]
  return DIGITS[lowDigit] + midpoint(low.slice(1), '')
}

// pinBetween is the key of a pin placed after before and ahead of after, each null at that end of the pinned threads.
export function pinBetween(before: string | null, after: string | null): string {
  return midpoint(before ?? '', after ?? '')
}

export const byPin = (a: { pin: string }, b: { pin: string }) => (a.pin < b.pin ? -1 : a.pin > b.pin ? 1 : 0)

// topPin is the key of a pin placed above every pin in keys.
export function topPin(keys: string[]): string {
  const first = keys.filter((k) => k !== '').sort()[0]
  return pinBetween(null, first ?? null)
}

type Pinnable = { id: string; pin: string }

// pinDropOrder is the key of dragged dropped into gap index of pinned, the pinned threads as shown, where gap 0 is above
// the first. It is null when the drop leaves dragged where it was.
export function pinDropOrder(pinned: Pinnable[], dragged: Pinnable, index: number): string | null {
  const from = pinned.findIndex((p) => p.id === dragged.id)
  if (from >= 0 && (index === from || index === from + 1)) return null
  const others = pinned.filter((p) => p.id !== dragged.id)
  const at = from >= 0 && index > from ? index - 1 : index
  return pinBetween(others[at - 1]?.pin ?? null, others[at]?.pin ?? null)
}
