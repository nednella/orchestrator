import assert from 'node:assert/strict'
import { test } from 'node:test'
import { forgettable, holdForget } from './deleting.ts'

test('a thread whose delete runs is not forgotten when its row leaves the list', () => {
  const deleting = new Map([['shop/a', ['shop/a', 'shop/b']]])
  assert.deepEqual(forgettable(['shop/a', 'shop/b', 'shop/c'], deleting), ['shop/c'])
})

test('every thread is forgotten once no delete holds it, as after a refusal or the end of a delete', () => {
  assert.deepEqual(forgettable(['shop/a', 'shop/b'], new Map()), ['shop/a', 'shop/b'])
})

test('a forget holds every thread of its project, so the rows it hides keep what the app keeps of them', () => {
  const deleting = new Map()
  const held = holdForget(deleting, 'shop', [
    { id: 'shop/a', project: 'shop' },
    { id: 'shop/s', project: 'shop' },
    { id: 'home/c', project: 'home' },
  ])
  assert.deepEqual(held, ['shop/a', 'shop/s'])
  assert.deepEqual(forgettable(['shop/a', 'shop/s', 'home/c'], deleting), ['home/c'])
})

test('a forget leaves the family of a delete that runs as it is, so its refusal lets go of only its own', () => {
  const deleting = new Map([['shop/a', ['shop/a', 'shop/b']]])
  const held = holdForget(deleting, 'shop', [
    { id: 'shop/a', project: 'shop' },
    { id: 'shop/b', project: 'shop' },
    { id: 'shop/c', project: 'shop' },
  ])
  assert.deepEqual(held, ['shop/c'])
  held.forEach((id) => deleting.delete(id))
  assert.deepEqual([...deleting], [['shop/a', ['shop/a', 'shop/b']]])
})
