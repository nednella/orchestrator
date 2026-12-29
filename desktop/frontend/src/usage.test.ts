import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { Limits } from './types.ts'
import { limitNotice, liveColor, providerColor, providerInk, resetsIn, usageRows } from './usage.ts'

const now = Date.UTC(2026, 10, 26, 12, 0)
const limits = (windows: Limits['windows']): Limits => ({ provider: 'claude', providerLabel: 'Claude', windows, at: now, unsupported: false, error: '' })

test('percent left from get_usage', () => {
  const rows = usageRows(limits([
    { group: '', name: 'five_hour', label: 'Session', left: 74.5, resetsAt: now + 3 * 3_600_000 },
    { group: '', name: 'seven_day', label: 'Weekly', left: 60, resetsAt: now + (4 * 24 + 11) * 3_600_000 },
    { group: '', name: 'model:Fable', label: 'Weekly · Fable', left: 100, resetsAt: now + (4 * 24 + 11) * 3_600_000 },
    { group: '', name: 'spend', label: 'Monthly spend', left: 70, resetsAt: 0 },
  ]), now)
  assert.deepEqual(rows.map((r) => [r.label, r.left, r.resetsIn]), [
    ['Session', 75, '3h'],
    ['Weekly', 60, '4d 11h'],
    ['Weekly · Fable', 100, '4d 11h'],
    ['Monthly spend', 70, ''],
  ])
})

test('pace against the time left of a window', () => {
  const pace = (name: string, left: number, hoursAhead: number) => {
    const [row] = usageRows(limits([{ group: '', name, label: '', left, resetsAt: hoursAhead ? now + hoursAhead * 3_600_000 : 0 }]), now)
    return [row.timeLeft, row.pace]
  }
  assert.deepEqual(pace('five_hour', 40, 2.5), [50, 'ahead'])
  assert.deepEqual(pace('five_hour', 45, 2.5), [50, 'on'])
  assert.deepEqual(pace('five_hour', 55, 2.5), [50, 'on'])
  assert.deepEqual(pace('seven_day', 60, 84), [50, 'under'])
  assert.deepEqual(pace('model:Fable', 60, 84), [50, 'under'])
  assert.deepEqual(pace('minutes:43200', 50, 15 * 24), [50, 'on'])
  assert.deepEqual(pace('five_hour', 100, 6), [100, 'on'])
  assert.deepEqual(pace('five_hour', 40, 0), [null, null])
  assert.deepEqual(pace('spend', 40, 24), [null, null])
  assert.deepEqual(pace('new-daily', 40, 24), [null, null])
})

test('notices beside the windows', () => {
  const read = limits([{ group: '', name: 'five_hour', label: 'Session', left: 40, resetsAt: 0 }])
  assert.equal(limitNotice(read), '')
  assert.equal(limitNotice({ ...read, error: 'no answer' }), 'Claude: Could not read plan limits.')
  assert.equal(limitNotice({ ...read, unsupported: true }), 'This Claude does not report plan limits. The windows show what its latest turn said.')
  assert.equal(limitNotice(limits([])), 'Claude gave no plan limits.')
  assert.equal(limitNotice({ ...limits([]), at: 0 }), '')
})

test('windows of one name in two groups', () => {
  const rows = usageRows(limits([
    { group: 'Gemini models', name: 'five_hour', label: 'Session', left: 80, resetsAt: 0 },
    { group: 'Other models', name: 'five_hour', label: 'Session', left: 100, resetsAt: 0 },
  ]), now)
  assert.deepEqual(rows.map((r) => [r.label, r.left]), [['Session · Gemini models', 80], ['Session · Other models', 100]])
})

test('stream utilization is scaled', () => {
  // A turn's rate_limit event says 0.96 of the week is used; Go keeps it as 4 left, to a hundredth.
  const [row] = usageRows(limits([{ group: '', name: 'seven_day', label: 'Weekly', left: 4.0000000000000036, resetsAt: now + 45 * 60_000 }]), now)
  assert.equal(row.left, 4)
  assert.equal(row.resetsIn, '45m')
  const [over] = usageRows(limits([{ group: '', name: 'five_hour', label: 'Session', left: -3, resetsAt: now - 1 }]), now)
  assert.deepEqual([over.left, over.resetsIn, over.timeLeft], [0, '', 0])
})

test('resets in', () => {
  const cases: [number, string][] = [
    [45 * 60_000, '45m'],
    [(2 * 60 + 5) * 60_000 + 59_000, '2h 5m'],
    [2 * 3_600_000, '2h'],
    [(3 * 24 + 4) * 3_600_000 + 30 * 60_000, '3d 4h'],
    [2 * 24 * 3_600_000, '2d'],
    [59 * 60_000 + 59_999, '59m'],
    [20_000, '1m'],
    [0, ''],
    [-5_000, ''],
  ]
  for (const [ms, want] of cases) assert.equal(resetsIn(ms), want, `${ms} ms`)
})

test('provider colours', () => {
  assert.equal(providerColor('claude'), 'var(--provider-claude, var(--provider-other))')
  assert.equal(providerColor('new'), 'var(--provider-new, var(--provider-other))')
  assert.equal(providerInk('claude'), 'var(--agent-claude, var(--provider-other))')
  assert.equal(liveColor('new'), 'var(--provider-new, var(--claude-mark))')
})
