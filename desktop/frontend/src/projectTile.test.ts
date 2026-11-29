import assert from 'node:assert/strict'
import { test } from 'node:test'
import { swatchStep, tileAriaLabel, tileHue, tileLabels, tileLight, tileStyle } from './projectTile.ts'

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

test('a tile lights red for a thread that needs the owner, over green for one at work', () => {
  assert.equal(tileLight(2, 3), 'waiting')
  assert.equal(tileLight(0, 1), 'working')
  assert.equal(tileLight(0, 0), null)
})

test('a tile names the project and the threads that need the owner or work', () => {
  assert.equal(tileAriaLabel('orchestrator', { waiting: 2, working: 3, idle: 1, settled: 4 }), 'orchestrator, 2 need attention, 3 working')
  assert.equal(tileAriaLabel('api', { waiting: 1, working: 0, idle: 0, settled: 2 }), 'api, 1 needs attention')
  assert.equal(tileAriaLabel('docs', { waiting: 0, working: 1, idle: 2, settled: 0 }), 'docs, 1 working')
  assert.equal(tileAriaLabel('website', { waiting: 0, working: 0, idle: 0, settled: 3 }), 'website')
})

test('the arrows move through the colour grid, then to the Custom strip and Random, and left leaves it', () => {
  assert.equal(swatchStep(0, 'ArrowRight'), 1)
  assert.equal(swatchStep(4, 'ArrowRight'), 5)
  assert.equal(swatchStep(9, 'ArrowRight'), 9)
  assert.equal(swatchStep(11, 'ArrowRight'), 11)
  assert.equal(swatchStep(3, 'ArrowLeft'), 2)
  assert.equal(swatchStep(0, 'ArrowLeft'), 'back')
  assert.equal(swatchStep(5, 'ArrowLeft'), 'back')
  assert.equal(swatchStep(11, 'ArrowLeft'), 'back')
  assert.equal(swatchStep(2, 'ArrowDown'), 7)
  assert.equal(swatchStep(7, 'ArrowDown'), 10)
  assert.equal(swatchStep(10, 'ArrowDown'), 11)
  assert.equal(swatchStep(11, 'ArrowDown'), 11)
  assert.equal(swatchStep(11, 'ArrowUp'), 10)
  assert.equal(swatchStep(10, 'ArrowUp'), 5)
  assert.equal(swatchStep(7, 'ArrowUp'), 2)
  assert.equal(swatchStep(2, 'ArrowUp'), 2)
  assert.equal(swatchStep(2, 'Enter'), null)
})

test('on the Custom strip the left and right arrows move the hue, not the focus', () => {
  assert.equal(swatchStep(10, 'ArrowLeft'), null)
  assert.equal(swatchStep(10, 'ArrowRight'), null)
})

test('a tile has the hue of its colour or the hue the config holds, and a grey has none', () => {
  assert.equal(tileHue('teal'), 195)
  assert.equal(tileHue('145'), 145)
  assert.equal(tileHue('0'), 0)
  assert.equal(tileHue('steel'), null)
  assert.equal(tileHue('360'), null)
  assert.equal(tileHue(''), null)
  assert.deepEqual(tileStyle('145'), { '--tile-hue': 145 })
  assert.deepEqual(tileStyle('silver'), {})
})
