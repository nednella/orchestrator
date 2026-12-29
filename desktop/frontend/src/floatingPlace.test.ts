import assert from 'node:assert/strict'
import { test } from 'node:test'
import { floatingPlace } from './floatingPlace.ts'

const view = { width: 900, height: 700 }
const menu = { width: 200, height: 300 }

test('a popup opens down and to the right of its point', () => {
  assert.deepEqual(floatingPlace({ x: 100, y: 50 }, menu, view), { x: 100, y: 50 })
})

test('a popup stays inside the right and the bottom edge', () => {
  assert.deepEqual(floatingPlace({ x: 850, y: 650 }, menu, view), { x: 696, y: 350 })
})

test('a popup above its point ends at it', () => {
  assert.deepEqual(floatingPlace({ x: 800, y: 636 }, menu, view, true), { x: 600, y: 336 })
})

test('a popup above its point stays inside the smallest window', () => {
  assert.deepEqual(floatingPlace({ x: 354, y: 300 }, { width: 388, height: 328 }, { width: 420, height: 360 }, true), { x: 4, y: 4 })
})
