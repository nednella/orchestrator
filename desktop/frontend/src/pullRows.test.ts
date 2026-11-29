import assert from 'node:assert/strict'
import { test } from 'node:test'
import { pullsShown } from './pullRows.ts'
import type { RepoPull } from './types.ts'

const pull = (number: number, thread: string): RepoPull => ({ number, title: `PR ${number}`, draft: false, branch: `b${number}`, url: '', author: 'amy', createdAt: number, updatedAt: number, labels: [], asked: [], thread })

test("a read of another project is not the project's own", () => {
  const known = new Map([['b', [pull(7, '')]]])
  const read = { project: 'a', pulls: [pull(1, '')], error: 'x' }
  assert.equal(pullsShown(read, 'a', known).pulls?.[0].number, 1)
  assert.equal(pullsShown(read, 'a', known).error, 'x')
  assert.equal(pullsShown(read, 'b', known).pulls?.[0].number, 7)
  assert.equal(pullsShown(read, 'c', known).pulls, null)
})
