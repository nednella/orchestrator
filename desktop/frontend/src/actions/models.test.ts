import assert from 'node:assert/strict'
import { test } from 'node:test'
import { MOCK_AGENTS } from '../mockAgents.ts'
import { registerModelJump } from '../modelJump.ts'
import { modelActions } from './models.ts'

test('each model has a number shortcut that picks it in the open menu and does nothing when none is open', () => {
  const actions = modelActions(MOCK_AGENTS)
  assert.deepEqual(actions.map((x) => x.shortcut?.key), ['1', '2', '3', '4', '5', '6'])
  actions[1].run()
  const jumps: number[] = []
  const unregister = registerModelJump((n) => void jumps.push(n))
  actions[1].run()
  actions[3].run()
  unregister()
  actions[0].run()
  assert.deepEqual(jumps, [2, 4])
})

test('a long list has shortcuts for its first nine models', () => {
  assert.equal(modelActions([...MOCK_AGENTS, ...MOCK_AGENTS]).at(-1)?.shortcut?.key, '9')
})
