import type { api } from './api'
import { agentNamed } from './model.ts'
import { readStored, writeStored } from './storage.ts'
import type { Agent } from './types'

const KEY = 'orchestrator.agents'

const isRecord = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null
const hasTexts = (v: Record<string, unknown>, keys: string[]) => keys.every((key) => typeof v[key] === 'string')
const isEffort = (v: unknown) => isRecord(v) && hasTexts(v, ['id', 'label'])
const isModel = (v: unknown) => isRecord(v) && hasTexts(v, ['id', 'name', 'short', 'full']) && typeof v.fast === 'boolean' && Array.isArray(v.efforts) && v.efforts.every(isEffort)
const isAgent = (v: unknown): v is Agent => isRecord(v) && hasTexts(v, ['provider', 'providerLabel']) && isRecord(v.capabilities) && Array.isArray(v.models) && v.models.every(isModel)

// savedAgents is the list the app had last, so the first render has the models before Go answers; [] on a first run, and
// for a copy that is damaged or that another version of the app saved in another shape.
export function savedAgents(): Agent[] {
  const saved = readStored<unknown>(KEY, [])
  return Array.isArray(saved) && saved.every(isAgent) ? saved : []
}

export const saveAgents = (agents: Agent[]) => writeStored(KEY, agents)

type Ask = Pick<typeof api, 'agents' | 'models'>

// firstAgents is the list for the first render of a first run. It waits for the models of the default agent alone, since
// another one may be slow.
export async function firstAgents(ask: Ask): Promise<Agent[]> {
  const list = await ask.agents()
  const models = await ask.models(list[0].provider)
  return list.map((agent, i) => ({ ...agent, models: i === 0 ? models : [] }))
}

// readAgents asks for the agents, then for the models of all of them side by side, and gives update each change as its
// answer comes. An agent that cannot give its models keeps the ones it has, with the reason.
export async function readAgents(ask: Ask, update: (change: (agents: Agent[]) => Agent[]) => void) {
  const list = await ask.agents()
  update((agents) => list.map((agent) => ({ ...agent, models: agentNamed(agents, agent.provider)?.models ?? [] })))
  const read = async (provider: string) => {
    const answer = await ask.models(provider).then(
      (models) => ({ models }),
      (err: unknown) => ({ modelsError: String(err) }),
    )
    update((agents) => agents.map((agent) => (agent.provider === provider ? { ...agent, ...answer } : agent)))
  }
  await Promise.all(list.map(({ provider }) => read(provider)))
}
