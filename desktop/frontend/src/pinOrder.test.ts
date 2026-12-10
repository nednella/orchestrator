import { test } from 'node:test'
import assert from 'node:assert/strict'
import { pinBetween, pinDropOrder } from './pinOrder.ts'

const valid = (key: string) => /^[a-z]+$/.test(key) && !key.endsWith('a')

test('the first pin goes in the middle', () => {
  assert.equal(pinBetween(null, null), 'n')
})

test('a pin sorts between its neighbours', () => {
  for (const [before, after] of [
    [null, 'n'],
    ['n', null],
    ['m', 'n'],
    ['a', 'b'],
    [null, 'ab'],
    ['az', 'b'],
    ['n', 'nb'],
    ['zz', null],
    [null, 'b'],
  ] as const) {
    const key = pinBetween(before, after)
    assert.equal(valid(key), true, `${key} between ${before} and ${after}`)
    assert.equal(before === null || before < key, true, `${before} < ${key}`)
    assert.equal(after === null || key < after, true, `${key} < ${after}`)
  }
})

test('pins dropped again and again keep their order and stay short', () => {
  const keys: string[] = []
  let seed = 7
  const next = () => (seed = (seed * 48271) % 2147483647)
  for (let i = 0; i < 500; i++) {
    const at = next() % (keys.length + 1)
    keys.splice(at, 0, pinBetween(keys[at - 1] ?? null, keys[at] ?? null))
  }
  assert.deepEqual([...keys].sort(), keys)
  assert.equal(new Set(keys).size, keys.length)
  assert.equal(keys.every(valid), true)
  assert.equal(keys.every((k) => k.length <= 64), true, 'the app takes keys of at most 64 letters')
})

test('pins dropped on top again and again stay valid', () => {
  let top = pinBetween(null, null)
  for (let i = 0; i < 60; i++) {
    const key = pinBetween(null, top)
    assert.equal(valid(key) && key < top, true, `${key} before ${top}`)
    top = key
  }
  assert.equal(top.length <= 64, true)
})

test('a drop goes into the gap it was dropped in', () => {
  const pinned = [
    { id: 'a', pin: 'g' },
    { id: 'b', pin: 'n' },
    { id: 'c', pin: 't' },
  ]
  const order = (id: string, index: number) => {
    const dragged = pinned.find((p) => p.id === id) ?? { id, pin: '' }
    const key = pinDropOrder(pinned, dragged, index)
    if (key === null) return null
    return [...pinned.filter((p) => p.id !== id), { id, pin: key }].sort((x, y) => (x.pin < y.pin ? -1 : 1)).map((p) => p.id).join('')
  }
  assert.equal(order('c', 0), 'cab', 'the last to the top')
  assert.equal(order('a', 3), 'bca', 'the first to the end')
  assert.equal(order('a', 2), 'bac', 'the first below the second')
  assert.equal(order('c', 1), 'acb', 'the last above the second')
  assert.equal(order('b', 1), null, 'its own gap above')
  assert.equal(order('b', 2), null, 'its own gap below')
  assert.equal(order('new', 0), 'newabc', 'a new pin at the top')
  assert.equal(order('new', 2), 'abnewc', 'a new pin between two')
  assert.equal(order('new', 3), 'abcnew', 'a new pin at the end')
})
