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
