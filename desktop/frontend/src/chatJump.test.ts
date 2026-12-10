import assert from 'node:assert/strict'
import { test } from 'node:test'
import { jumpIndex } from './chatJump.ts'
import type { TimelineItem } from './chatTimeline.ts'

const card = (child: string): TimelineItem => ({ kind: 'child', key: `child-${child}`, at: 0, call: `call-${child}`, child, title: child, error: false, expired: false })
const result = (child: string, n: number): TimelineItem => ({ kind: 'childResult', key: `result-${child}-${n}`, at: 0, child, text: `result ${n}` })
const ask = (child: string): TimelineItem => ({ kind: 'childAsk', key: `child-ask-${child}`, child })
const notice: TimelineItem = { kind: 'notice', key: 'n', at: 0, text: 'x', error: false }

test("a jump to a child's card shows its latest result", () => {
  const items = [card('a'), card('b'), result('a', 1), notice, result('a', 2), result('b', 1)]
  assert.equal(jumpIndex(items, 'a', 'card'), 4)
})

test('a child with no result shows the card its delegation made', () => {
  assert.equal(jumpIndex([notice, card('a'), result('b', 1)], 'a', 'card'), 1)
})

test("a jump to a child's ask shows only its ask", () => {
  const items = [card('a'), result('a', 1), ask('b'), ask('a')]
  assert.equal(jumpIndex(items, 'a', 'ask'), 3)
  assert.equal(jumpIndex([card('a')], 'a', 'ask'), -1, 'no ask row: nothing to show')
  assert.equal(jumpIndex([card('b')], 'a', 'card'), -1, 'no card of the child: nothing to show')
})
