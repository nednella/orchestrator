import assert from 'node:assert/strict'
import { test } from 'node:test'
import { spendSummary, threadSpend, threadSpendNote, tokenCount } from './spend.ts'

test('a short token count keeps three figures at most', () => {
  assert.equal(tokenCount(412_000_000, true), '412M')
  assert.equal(tokenCount(4_400_000, true), '4.4M')
  assert.equal(tokenCount(57_340_000, true), '57.3M')
  assert.equal(tokenCount(12_345, true), '12.3k')
  assert.equal(tokenCount(999_700, true), '1M')
  assert.equal(tokenCount(850, true), '850')
})

test('a token count keeps its precision unless asked for short', () => {
  assert.equal(tokenCount(4_400_000), '4.40M')
  assert.equal(tokenCount(412_000_000), '412.0M')
})

test('a cost never hides the tokens that have no price', () => {
  const priced = { tokens: 100_000, cost: 1.234, unpriced: 0 }
  const mixed = { tokens: 141_000, cost: 1.234, unpriced: 41_000 }
  const unpriced = { tokens: 41_000, cost: 0, unpriced: 41_000 }
  assert.deepEqual([priced, mixed, unpriced].map(threadSpend), ['~$1.23', '~$1.23+', ''])
  assert.deepEqual([priced, mixed, unpriced].map(threadSpendNote), [
    '100k tokens so far, estimated at API list prices',
    '141k tokens so far, estimated at API list prices; 41k of them have no known price and are not in the cost',
    '41k tokens so far, with no known price',
  ])
  assert.deepEqual([priced, mixed, unpriced].map(spendSummary), ['$1.23 · 100k tokens', '$1.23 · 141k tokens, 41k of them with no known price', '41k tokens'])
  assert.equal(spendSummary({ tokens: 0, cost: 0, unpriced: 0 }), '$0.00 · 0 tokens')
  assert.equal(threadSpend({ tokens: 0, cost: 0, unpriced: 0 }), '')
})
