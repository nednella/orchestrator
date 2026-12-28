import assert from 'node:assert/strict'
import { test } from 'node:test'
import { MOCK_AGENTS } from './mockAgents.ts'
import { effortPick, emptyList, firstTab, listedModels, reasoningChosen, reasoningLevels, toggled, ultracodeEffort } from './modelMenu.ts'
import type { Agent } from './types'

const OTHER: Agent = { ...MOCK_AGENTS[0], provider: 'other', models: [{ ...MOCK_AGENTS[0].models[2], id: 'other/claude-opus-5-5' }] }
const CLAUDE = MOCK_AGENTS.slice(0, 1)
const TWO = [...CLAUDE, OTHER]
const listed = (tab: string, query: string, favorites: string[], agents = CLAUDE) => listedModels(agents, tab, query, favorites).map((m) => m.id)

test('the Claude tab lists every model with the starred ones first', () => {
  assert.deepEqual(listed('claude', '', []), ['fable', 'opus', 'claude-opus-5-5', 'sonnet', 'claude-sonnet-5-5', 'haiku'])
  assert.deepEqual(listed('claude', '', ['haiku', 'opus']), ['opus', 'haiku', 'fable', 'claude-opus-5-5', 'sonnet', 'claude-sonnet-5-5'])
})

test('the Favourites tab lists only the starred models', () => {
  assert.deepEqual(listed('favorites', '', ['sonnet']), ['sonnet'])
  assert.deepEqual(listed('favorites', '', []), [])
})

test('a search matches the name without regard to case', () => {
  assert.deepEqual(listed('claude', 'OPUS', []), ['opus', 'claude-opus-5-5'])
  assert.deepEqual(listed('claude', ' 5.5 ', []), ['claude-opus-5-5', 'claude-sonnet-5-5', 'haiku'])
  assert.deepEqual(listed('claude', 'zzz', []), [])
  assert.deepEqual(listed('claude', 'sonnet', []), ['sonnet', 'claude-sonnet-5-5'])
})

test('a search covers the models of every agent whatever the tab, the starred ones first', () => {
  const found = ['claude-opus-5-5', 'opus', 'other/claude-opus-5-5']
  for (const tab of ['favorites', 'claude', 'other']) assert.deepEqual(listed(tab, 'opus', ['claude-opus-5-5', 'haiku'], TWO), found, tab)
})

test('an empty list says why it is empty', () => {
  const none = { ...OTHER, models: [] }
  assert.equal(emptyList([...CLAUDE, none], 'other', ''), 'Reading the models')
  assert.equal(emptyList([{ ...none, modelsError: 'Other did not give its models' }], 'other', ''), 'Other did not give its models')
  assert.equal(emptyList(TWO, 'favorites', ''), 'No favorites here')
  assert.equal(emptyList(TWO, 'favorites', 'zzz'), 'No models found')
})

test('the menu opens on Favourites only when a starred model is on offer', () => {
  assert.equal(firstTab(CLAUDE, [], CLAUDE[0]), 'claude')
  assert.equal(firstTab(CLAUDE, ['gone'], CLAUDE[0]), 'claude')
  assert.equal(firstTab(CLAUDE, ['haiku'], CLAUDE[0]), 'favorites')
})

test('toggling a star adds the model last or takes it out', () => {
  assert.deepEqual(toggled(['opus'], 'haiku'), ['opus', 'haiku'])
  assert.deepEqual(toggled(['opus', 'haiku'], 'opus'), ['haiku'])
})

test('the Reasoning column leaves ultracode to its toggle and shows xhigh while it is on', () => {
  assert.deepEqual(reasoningLevels(MOCK_AGENTS[0], 'opus').map((e) => e.id), ['low', 'medium', 'high', 'xhigh', 'max'])
  assert.equal(reasoningChosen('ultracode'), 'xhigh')
  assert.equal(reasoningChosen('high'), 'high')
})

test('an effort pick that is the default is saved as the empty choice', () => {
  assert.equal(effortPick('medium', 'medium'), '')
  assert.equal(effortPick('high', 'medium'), 'high')
  assert.equal(ultracodeEffort(true), 'ultracode')
  assert.equal(ultracodeEffort(false), 'xhigh')
})

test('each agent has a tab of its models, and Favourites holds those of all', () => {
  assert.deepEqual(listed('other', '', [], TWO), ['other/claude-opus-5-5'])
  assert.equal(listed('claude', '', [], TWO).length, 6)
  assert.deepEqual(listed('favorites', '', ['other/claude-opus-5-5', 'opus'], TWO), ['opus', 'other/claude-opus-5-5'])
  assert.equal(firstTab(TWO, [], OTHER), 'other')
  assert.equal(firstTab(TWO, [], undefined), 'favorites')
})
