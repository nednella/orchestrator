import type { CSSProperties } from 'react'
import type { State } from './types'

// The label of each project's tile, in the rail's order: the first and last letters of its name, or the next free
// fallback when an earlier project has that pair or another project is named it.
export function tileLabels(names: string[]): string[] {
  const upper = names.map((name) => name.toUpperCase())
  const taken = new Set<string>()
  return upper.map((name, i) => {
    const words = name.split(/[^A-Z0-9]+/).filter(Boolean)
    const candidates = [
      name.length === 1 ? name : name[0] + name.slice(-1),
      name.slice(0, 2),
      words.length > 1 ? words[0][0] + words[1][0] : '',
      ...Array.from({ length: 10 }, (_, n) => `${name[0]}${n}`),
    ]
    const label = candidates.find((c) => c && !taken.has(c) && !upper.some((o, j) => j !== i && o === c)) ?? name[0]
    taken.add(label)
    return label
  })
}

// The hue of each colour a project's tile can have that is not a grey. Each is a gradient of the tokens
// --project-tile-from-* and --project-tile-to-*, as a hue of the owner's own is.
const PROJECT_HUES: Record<string, number> = { teal: 195, cyan: 212, sky: 230, blue: 250, indigo: 270, violet: 290, purple: 308, magenta: 328 }

// The colours a project's tile can have, in the order the menu offers them, as project.Colors in Go names them.
export const PROJECT_COLORS = [...Object.keys(PROJECT_HUES), 'steel', 'silver']

export const SWATCH_COLUMNS = 5

// tileHue is the hue of a tile's colour: a colour's own, or a hue of the owner's, which the config keeps as its
// degrees. A grey, and no colour, have none.
export function tileHue(color: string): number | null {
  if (color in PROJECT_HUES) return PROJECT_HUES[color]
  return /^\d{1,3}$/.test(color) && Number(color) < 360 ? Number(color) : null
}

// tileStyle gives a tile with a hue the hue its gradient is made of.
export function tileStyle(color: string): CSSProperties {
  const hue = tileHue(color)
  return hue === null ? {} : ({ '--tile-hue': hue } as CSSProperties)
}

// Where an arrow key moves in the colour submenu: the swatches in rows of SWATCH_COLUMNS, then the Custom strip, at
// index PROJECT_COLORS.length, and the Random row after it. 'back' leaves the submenu for its row; null is a key that
// does not move, which on the strip moves its hue.
export function swatchStep(at: number, key: string): number | 'back' | null {
  const strip = PROJECT_COLORS.length
  const random = strip + 1
  const lastRow = strip - SWATCH_COLUMNS
  switch (key) {
    case 'ArrowLeft':
      if (at === strip) return null
      return at === random || at % SWATCH_COLUMNS === 0 ? 'back' : at - 1
    case 'ArrowRight':
      if (at === strip) return null
      return at < strip - 1 ? at + 1 : at
    case 'ArrowDown':
      if (at >= strip) return random
      return at < lastRow ? at + SWATCH_COLUMNS : strip
    case 'ArrowUp':
      if (at === random) return strip
      if (at === strip) return lastRow
      return at >= SWATCH_COLUMNS ? at - SWATCH_COLUMNS : at
    default:
      return null
  }
}

// The light on a project's tile: red while a thread of the project needs the owner, else green while one works.
export function tileLight(waiting: number, working: number): 'waiting' | 'working' | null {
  if (waiting > 0) return 'waiting'
  return working > 0 ? 'working' : null
}

// What a screen reader says for a project's tile: its name and how many of its threads need the owner or work.
export function tileAriaLabel(name: string, counts: Record<State, number>): string {
  const parts = [name]
  if (counts.waiting > 0) parts.push(`${counts.waiting} ${counts.waiting === 1 ? 'needs' : 'need'} attention`)
  if (counts.working > 0) parts.push(`${counts.working} working`)
  return parts.join(', ')
}
