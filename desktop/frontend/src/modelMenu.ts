import { agentNamed, effortsOf } from './model.ts'
import type { Agent, Model } from './types'

// A tab is Favourites or an agent, by its provider.
export type ModelTab = string

export const FAVORITES = 'favorites'

// The models the menu lists: the starred ones in the Favourites tab, every model of the agent in its own tab, and for a
// search on the name those of every agent, whatever the tab. The starred ones go first.
export function listedModels(agents: Agent[], tab: ModelTab, query: string, favorites: string[]): Model[] {
  const needle = query.trim().toLowerCase()
  const starred = (m: Model) => favorites.includes(m.id)
  const all = agents.flatMap((a) => a.models)
  if (needle === '' && tab === FAVORITES) return all.filter(starred)
  const found = needle === '' ? (agentNamed(agents, tab)?.models ?? []) : all.filter((m) => m.name.toLowerCase().includes(needle))
  return [...found.filter(starred), ...found.filter((m) => !starred(m))]
}

// The line in place of an empty list: an agent with no models has not given them yet, or could not.
export function emptyList(agents: Agent[], tab: ModelTab, query: string): string {
  if (query.trim() !== '') return 'No models found'
  if (tab === FAVORITES) return 'No favorites here'
  return agentNamed(agents, tab)?.modelsError ?? 'Reading the models'
}

// The tab the menu opens on: Favourites when a starred model is on offer, else the tab of the agent whose model shows.
export function firstTab(agents: Agent[], favorites: string[], agent: Agent | undefined): ModelTab {
  if (listedModels(agents, FAVORITES, '', favorites).length > 0) return FAVORITES
  return agent?.provider ?? FAVORITES
}

export function toggled(favorites: string[], id: string): string[] {
  return favorites.includes(id) ? favorites.filter((x) => x !== id) : [...favorites, id]
}

// The levels the Reasoning column lists. Ultracode is the toggle beside them, xhigh underneath, so xhigh shows as chosen.
export const reasoningLevels = (agent: Agent | undefined, model: string) => effortsOf(agent, model).filter((e) => e.id !== 'ultracode')

export const reasoningChosen = (effort: string) => (effort === 'ultracode' ? 'xhigh' : effort)

// The effort the app saves for a pick: '' for the default, so the issue's labels and the action still choose.
export const effortPick = (id: string, defaultEffort: string) => (id === defaultEffort ? '' : id)

// The effort that turns ultracode on or off.
export const ultracodeEffort = (on: boolean) => (on ? 'ultracode' : 'xhigh')
