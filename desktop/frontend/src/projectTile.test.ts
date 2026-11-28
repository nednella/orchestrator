import assert from 'node:assert/strict'
import { test } from 'node:test'
import { tileLabels } from './projectTile.ts'

test('a tile shows the first and last letters of the name', () => {
  assert.deepEqual(tileLabels(['orchestrator', 'api', 'docs']), ['OR', 'AI', 'DS'])
})

test('a one-character name shows that character', () => {
  assert.deepEqual(tileLabels(['x']), ['X'])
})

test('a later project whose pair is taken gets the next free fallback', () => {
  assert.deepEqual(tileLabels(['orchestrator', 'operator']), ['OR', 'OP'])
  assert.deepEqual(tileLabels(['shop', 'ship', 'strip']), ['SP', 'SH', 'ST'])
  assert.deepEqual(tileLabels(['web-app', 'wasp']), ['WP', 'WA'])
  assert.deepEqual(tileLabels(['my-shop', 'mop', 'mo-solo']), ['MP', 'MO', 'MS'])
})

test('a tile does not take the name of another project, and runs out of letters into numbers', () => {
  assert.deepEqual(tileLabels(['axb', 'ab', 'axxb']), ['AX', 'AB', 'A0'])
})
