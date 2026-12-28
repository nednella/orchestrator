import assert from 'node:assert/strict'
import { test } from 'node:test'
import { MOCK_AGENTS } from './mockAgents.ts'
import { agentNamed, agentOf, effortName, effortsOf, modelAlias, modelName, optionsAfterModel, supportsFast } from './model.ts'
import type { Agent } from './types'

const efforts = [{ id: 'low', label: 'Low' }, { id: 'deep', label: 'Deep' }]
// A second agent, with a model that has the id of one of Claude's behind its prefix.
const OTHER: Agent = { ...MOCK_AGENTS[0], provider: 'other', providerLabel: 'Other', models: [{ id: 'other/claude-opus-5-5', name: 'Opus 5.5 (Other)', short: 'Opus 5.5 (Other)', full: 'other/claude-opus-5-5', efforts, fast: false }] }
const TWO = [...MOCK_AGENTS, OTHER]
const CLAUDE = MOCK_AGENTS[0]
const ids = (agent: Agent | undefined, model: string) => effortsOf(agent, model).map((e) => e.id)

test('fast mode is offered for the models Claude gives it, by alias or full id', () => {
  assert.equal(supportsFast(CLAUDE, 'fable'), true)
  assert.equal(supportsFast(CLAUDE, 'claude-fable-5-2'), true)
  assert.equal(supportsFast(CLAUDE, 'claude-opus-5-5[1m]'), true)
  assert.equal(supportsFast(CLAUDE, 'opus'), false)
  assert.equal(supportsFast(CLAUDE, 'claude-opus-5-6'), false)
  assert.equal(supportsFast(CLAUDE, 'sonnet'), false)
  assert.equal(supportsFast(CLAUDE, 'haiku'), false)
  assert.equal(supportsFast(CLAUDE, ''), false)
  assert.equal(supportsFast(CLAUDE, 'opusplan'), false)
})

test('a full id is its alias for the latest of a family, and itself for an earlier one', () => {
  assert.equal(modelAlias(CLAUDE, 'claude-opus-5-6[1m]'), 'opus')
  assert.equal(modelAlias(CLAUDE, 'claude-sonnet-5-6'), 'sonnet')
  assert.equal(modelAlias(CLAUDE, 'claude-opus-5-5[1m]'), 'claude-opus-5-5')
  assert.equal(modelName(CLAUDE, 'claude-opus-5-6'), 'Opus 5.6')
  assert.equal(modelName(CLAUDE, 'claude-sonnet-5-5'), 'Sonnet 5.5')
})

test('ultracode comes after max, for the models that have it', () => {
  assert.deepEqual(ids(CLAUDE, 'opus'), ['low', 'medium', 'high', 'xhigh', 'max', 'ultracode'])
  assert.equal(effortName(CLAUDE, 'ultracode'), 'Ultracode')
  assert.deepEqual(ids(CLAUDE, 'some-other-model'), ['low', 'medium', 'high', 'xhigh', 'max'])
})

test('a model without an option turns it off', () => {
  assert.deepEqual(optionsAfterModel(CLAUDE, 'sonnet', true, 'high'), { fast: false, effort: 'high' })
  assert.deepEqual(optionsAfterModel(CLAUDE, 'claude-opus-5-5', true, 'ultracode'), { fast: true, effort: 'ultracode' })
  assert.deepEqual(optionsAfterModel(CLAUDE, 'some-other-model', false, 'ultracode'), { fast: false, effort: 'xhigh' })
})

test('a model change keeps the default effort', () => {
  assert.deepEqual(optionsAfterModel(CLAUDE, 'haiku', false, ''), { fast: false, effort: '' })
})

test('an id with a prefix is the model of that agent, and one with none is the default agent’s', () => {
  assert.equal(agentOf(TWO, 'claude-opus-5-5')?.provider, 'claude')
  assert.equal(agentOf(TWO, 'other/claude-opus-5-5')?.provider, 'other')
  assert.equal(agentOf(TWO, 'gone/claude-opus-5-5'), undefined)
  assert.equal(modelAlias(CLAUDE, 'claude-opus-5-5[1m]'), 'claude-opus-5-5')
  assert.equal(modelName(OTHER, 'other/claude-opus-5-5'), 'Opus 5.5 (Other)')
  assert.equal(modelName(undefined, 'gone/claude-opus-5-5'), 'gone/claude-opus-5-5')
  assert.equal(supportsFast(OTHER, 'other/claude-opus-5-5'), false)
  assert.deepEqual(ids(OTHER, 'other/claude-opus-5-5'), ['low', 'deep'])
})

test('a model the agent does not list shows its id and effort', () => {
  assert.equal(modelName(CLAUDE, 'claude-opus-4-1'), 'opus-4-1')
  assert.equal(modelName(CLAUDE, ''), '')
  assert.equal(effortName(CLAUDE, 'xhigh'), 'Extra High')
  assert.equal(effortName(CLAUDE, 'new'), 'new')
})

test('an effort the picked model does not take goes back to the default', () => {
  assert.deepEqual(optionsAfterModel(OTHER, 'other/claude-opus-5-5', true, 'high'), { fast: false, effort: '' })
  assert.deepEqual(optionsAfterModel(OTHER, 'other/claude-opus-5-5', false, 'ultracode'), { fast: false, effort: '' })
  assert.deepEqual(optionsAfterModel(OTHER, 'other/claude-opus-5-5', false, 'low'), { fast: false, effort: 'low' })
})

test('a thread’s model with a prefix that names no agent keeps the names and the efforts of the thread’s agent', () => {
  const agent = agentNamed(TWO, 'claude')
  assert.equal(modelName(agent, 'anthropic/claude-opus-5.5'), 'anthropic/claude-opus-5.5')
  assert.equal(effortName(agent, 'xhigh'), 'Extra High')
  assert.deepEqual(ids(agent, 'anthropic/claude-opus-5.5'), ['low', 'medium', 'high', 'xhigh', 'max'])
})

test('the efforts of a model that is not in the list go weakest first', () => {
  const effort = (id: string) => ({ id, label: id })
  const agent: Agent = { ...OTHER, models: [['low', 'high'], ['low', 'medium', 'high'], ['high', 'max'], []].map((list, i) => ({ ...OTHER.models[0], id: `other/${i}`, full: `other/${i}`, efforts: list.map(effort) })) }
  assert.deepEqual(ids(agent, 'other/new'), ['low', 'medium', 'high', 'max'])
})
