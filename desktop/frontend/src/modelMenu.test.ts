import assert from 'node:assert/strict'
import { test } from 'node:test'
import { MOCK_AGENTS } from './mockAgents.ts'
import { effortPick, firstTab, listedModels, reasoningChosen, reasoningLevels, toggled, ultracodeEffort } from './modelMenu.ts'
import type { Agent } from './types'

const OTHER: Agent = { ...MOCK_AGENTS[0], provider: 'other', models: [{ ...MOCK_AGENTS[0].models[2], id: 'other/claude-opus-5-5' }] }
const TWO = [...MOCK_AGENTS, OTHER]
const listed = (tab: string, query: string, favorites: string[], agents = MOCK_AGENTS) => listedModels(agents, tab, query, favorites).map((m) => m.id)

test('the Claude tab lists every model with the starred ones first', () => {
  assert.deepEqual(listed('claude', '', []), ['fable', 'opus', 'claude-opus-5-5', 'sonnet', 'claude-sonnet-5-5', 'haiku'])
  assert.deepEqual(listed('claude', '', ['haiku', 'opus']), ['opus', 'haiku', 'fable', 'claude-opus-5-5', 'sonnet', 'claude-sonnet-5-5'])
})

test('the Favourites tab lists only the starred models, and a search narrows them', () => {
  assert.deepEqual(listed('favorites', '', ['sonnet']), ['sonnet'])
  assert.deepEqual(listed('favorites', '', []), [])
  assert.deepEqual(listed('favorites', 'son', ['haiku', 'sonnet']), ['sonnet'])
})

test('a search matches the name without regard to case', () => {
  assert.deepEqual(listed('claude', 'OPUS', []), ['opus', 'claude-opus-5-5'])
  assert.deepEqual(listed('claude', ' 5.5 ', []), ['claude-opus-5-5', 'claude-sonnet-5-5', 'haiku'])
  assert.deepEqual(listed('claude', 'zzz', []), [])
  assert.deepEqual(listed('claude', 'sonnet', []), ['sonnet', 'claude-sonnet-5-5'])
})

test('the menu opens on Favourites only when a starred model is on offer', () => {
  assert.equal(firstTab(MOCK_AGENTS, [], MOCK_AGENTS[0]), 'claude')
  assert.equal(firstTab(MOCK_AGENTS, ['gone'], MOCK_AGENTS[0]), 'claude')
  assert.equal(firstTab(MOCK_AGENTS, ['haiku'], MOCK_AGENTS[0]), 'favorites')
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
