import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { TimelineItem } from './chatTimeline.ts'
import { familyMedia, resultSince, turnMedia } from './mediaFamily.ts'
import type { Evidence, Thread } from './types.ts'

const thread = (id: string, parent = ''): Thread => ({ id, title: `Title ${id}`, parent }) as Thread
const item = (id: string, at: number): Evidence => ({ id, kind: 'image', url: `/media/${id}.png`, text: '', caption: id, source: 'agent', at })

test('the family media lists the thread first, then each descendant that showed anything by its newest item', () => {
  const threads = [thread('lead'), thread('a', 'lead'), thread('b', 'lead'), thread('c', 'a'), thread('quiet', 'lead'), thread('other')]
  const evidence = { lead: [item('l1', 5)], a: [item('a1', 10), item('a2', 30)], b: [item('b1', 20)], c: [item('c1', 40)], other: [item('o1', 50)] }

  const newest = familyMedia(threads[0], threads, evidence, true)
  assert.deepEqual(
    newest.map((g) => [g.thread, g.own, g.items.map((i) => i.id)]),
    [
      ['lead', true, ['l1']],
      ['c', false, ['c1']],
      ['a', false, ['a2', 'a1']],
      ['b', false, ['b1']],
    ],
  )
  assert.equal(newest[1].title, 'Title c')
  assert.equal(newest.every((g) => g.items.every((i) => i.thread === g.thread)), true, 'each item names the thread that showed it')

  const oldest = familyMedia(threads[0], threads, evidence, false)
  assert.deepEqual(
    oldest.map((g) => [g.thread, g.items.map((i) => i.id)]),
    [
      ['lead', ['l1']],
      ['b', ['b1']],
      ['a', ['a1', 'a2']],
      ['c', ['c1']],
    ],
  )

  assert.deepEqual(
    familyMedia(threads[0], threads, { a: [item('a1', 1)] }, true).map((g) => g.thread),
    ['a'],
    'a thread that showed nothing has no group of its own',
  )
})

test("a result's media are what the child showed after its result before", () => {
  const items = [item('before', 10), item('first', 11), item('last', 20), item('after', 21)]
  assert.deepEqual(
    turnMedia(items, 10, 20).map((i) => i.id),
    ['first', 'last'],
  )
  assert.deepEqual(turnMedia(undefined, 0, 20), [])
})

test("resultSince is when the same child's result before came", () => {
  const result = (child: string, at: number): TimelineItem => ({ kind: 'childResult', key: `${child}${at}`, at, child, text: 'done' })
  const items = [result('a', 10), result('b', 15), { kind: 'working', key: 'w', startedAt: 16 } as TimelineItem, result('a', 20), result('b', 30)]
  assert.equal(resultSince(items, 0), 0)
  assert.equal(resultSince(items, 3), 10)
  assert.equal(resultSince(items, 4), 15)
})
