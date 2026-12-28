import assert from 'node:assert/strict'
import { test } from 'node:test'
import { firstAgents, readAgents, saveAgents, savedAgents } from './agents.ts'
import { MOCK_AGENTS } from './mockAgents.ts'
import type { Agent, Model } from './types'

const data = new Map<string, string>()
Object.assign(globalThis, {
  localStorage: {
    getItem: (key: string) => data.get(key) ?? null,
    setItem: (key: string, value: string) => void data.set(key, value),
    removeItem: (key: string) => void data.delete(key),
  },
})

const CLAUDE = MOCK_AGENTS[0]
const OTHER: Agent = { ...CLAUDE, provider: 'other', providerLabel: 'Other', models: [{ ...CLAUDE.models[0], id: 'other/one' }] }
const never = new Promise<Model[]>(() => {})
const ask = (others: () => Promise<Model[]>) => ({
  agents: async () => [CLAUDE, OTHER].map(({ provider, providerLabel, capabilities }) => ({ provider, providerLabel, capabilities })),
  models: async (provider: string) => (provider === 'claude' ? CLAUDE.models : others()),
})

test('the saved agents come back, and a first run has none', () => {
  data.clear()
  assert.deepEqual(savedAgents(), [])
  saveAgents([CLAUDE, OTHER])
  assert.deepEqual(savedAgents(), [CLAUDE, OTHER])
})

test('a saved copy that is damaged or has another shape counts as none', () => {
  const model = CLAUDE.models[0]
  const withModel = (change: object) => [{ ...CLAUDE, models: [{ ...model, ...change }] }]
  for (const saved of ['null', '{nope', '7', '{}', '[null]', '[{}]', JSON.stringify([{ ...CLAUDE, models: undefined }]), JSON.stringify([CLAUDE, { ...OTHER, models: null }]), JSON.stringify(withModel({ efforts: null })), JSON.stringify(withModel({ efforts: ['low'] })), JSON.stringify(withModel({ short: undefined }))]) {
    data.set('orchestrator.agents', saved)
    assert.deepEqual(savedAgents(), [], saved)
  }
})

test('the first render of a first run waits for the default agent alone', async () => {
  assert.deepEqual(await firstAgents(ask(() => never)), [CLAUDE, { ...OTHER, models: [] }])
})

test('a slow agent holds up no other', async () => {
  let agents: Agent[] = []
  void readAgents(ask(() => never), (change) => (agents = change(agents)))
  await new Promise((done) => setTimeout(done))
  assert.deepEqual(agents, [CLAUDE, { ...OTHER, models: [] }])
})

test('an agent that cannot give its models keeps its last ones with the reason until it answers, and one that has none loses them', async () => {
  let agents = [OTHER]
  const update = (change: (agents: Agent[]) => Agent[]) => (agents = change(agents))
  await readAgents(ask(() => Promise.reject('Other did not give its models')), update)
  assert.deepEqual(agents, [CLAUDE, { ...OTHER, modelsError: 'Other did not give its models' }])
  void readAgents(ask(() => never), update)
  await new Promise((done) => setTimeout(done))
  assert.deepEqual(agents, [CLAUDE, OTHER])
  await readAgents(ask(async () => []), update)
  assert.deepEqual(agents, [CLAUDE, { ...OTHER, models: [] }])
})
