import type { Agent, Effort, Model } from './types'

export function shortModel(model: string): string {
  return model.replace(/^claude-/, '')
}

// agentOf is the agent a model's id names before its "/"; an id with none is the default agent's, the first. A thread's
// agent is agentNamed, since the id of a thread's model may have a "/" that names no agent.
export function agentOf(agents: Agent[], model: string): Agent | undefined {
  const slash = model.indexOf('/')
  return slash < 0 ? agents[0] : agentNamed(agents, model.slice(0, slash))
}

export const agentNamed = (agents: Agent[], provider: string) => agents.find((a) => a.provider === provider)

// findModel is the model of an alias or a full id, such as claude-opus-5-5[1m]; undefined for one the agent does not list.
function findModel(agent: Agent | undefined, model: string): Model | undefined {
  const id = model.replace(/\[1m\]$/, '').replace(/-\d{8}$/, '')
  return agent?.models.find((m) => m.id === id || m.full === id)
}

// The id the menu has the model under; a model it does not list comes back as it is.
export const modelAlias = (agent: Agent | undefined, model: string) => findModel(agent, model)?.id ?? model

// The model's short name, else the id as the agent reports it; '' for none.
export const modelName = (agent: Agent | undefined, model: string) => findModel(agent, model)?.short ?? shortModel(model)

export const supportsFast = (agent: Agent | undefined, model: string) => findModel(agent, model)?.fast ?? false

// Every effort of the agent's models, weakest first: one that only some of them take goes after the one before it there,
// as Go's CheckModel orders them.
function allEfforts(agent: Agent | undefined): Effort[] {
  const all: Effort[] = []
  for (const { efforts } of agent?.models ?? []) {
    let at = 0
    for (const effort of efforts) {
      const i = all.findIndex((e) => e.id === effort.id)
      if (i < 0) all.splice(at++, 0, effort)
      else at = i + 1
    }
  }
  return all
}

// The efforts the model takes, weakest first: for a model its agent does not list, each one of the agent's but ultracode.
export const effortsOf = (agent: Agent | undefined, model: string) => findModel(agent, model)?.efforts ?? allEfforts(agent).filter((e) => e.id !== 'ultracode')

export const effortName = (agent: Agent | undefined, effort: string) => allEfforts(agent).find((e) => e.id === effort)?.label ?? effort

// The fast mode and effort a thread keeps when its model becomes model: fast mode goes off for a model with none, and an
// effort the model does not take for the default, or ultracode for the xhigh it runs at.
export function optionsAfterModel(agent: Agent | undefined, model: string, fast: boolean, effort: string): { fast: boolean; effort: string } {
  const takes = (id: string) => effortsOf(agent, model).some((e) => e.id === id)
  const instead = effort === 'ultracode' && takes('xhigh') ? 'xhigh' : ''
  return { fast: fast && supportsFast(agent, model), effort: takes(effort) ? effort : instead }
}
