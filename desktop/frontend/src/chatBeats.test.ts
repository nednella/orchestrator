import assert from 'node:assert/strict'
import { test } from 'node:test'
import { workBeats } from './chatBeats.ts'
import type { ToolCall, WorkStep } from './chatTimeline.ts'

const call = (id: string): ToolCall => ({ id, tool: 'Bash', input: {}, result: '', error: false })
const step = (id: string): WorkStep => ({ kind: 'call', call: call(id) })
const thought = (key: string): WorkStep => ({ kind: 'thought', key, text: `thinking ${key}`, live: false })

test('a thought takes the calls after it', () => {
  const beats = workBeats([thought('t1'), step('a'), step('b'), thought('t2'), step('c')])
  assert.deepEqual(beats.map((b) => b.key), ['t1', 't2'])
  assert.deepEqual(beats.map((b) => b.calls.map((c) => c.id)), [['a', 'b'], ['c']])
})

test('calls before any thought get a beat with no lead', () => {
  const t1 = thought('t1')
  assert.deepEqual(workBeats([step('a'), t1]), [
    { key: 'a', lead: null, calls: [call('a')] },
    { key: 't1', lead: t1, calls: [] },
  ])
})

test('a note leads a beat as a thought does', () => {
  const beats = workBeats([{ kind: 'note', key: 'n1', text: 'Reading the router.' }, step('a')])
  assert.equal(beats.length, 1)
  assert.equal(beats[0].lead?.kind, 'note')
  assert.deepEqual(beats[0].calls.map((c) => c.id), ['a'])
})

test('two thoughts in a row are two beats', () => {
  const beats = workBeats([thought('t1'), thought('t2')])
  assert.deepEqual(beats.map((b) => [b.key, b.calls.length]), [['t1', 0], ['t2', 0]])
})

test('no steps, no beats', () => {
  assert.deepEqual(workBeats([]), [])
})

test('a thought with no text leads no beat', () => {
  const empty: WorkStep = { kind: 'thought', key: 'e', text: '  ', live: false }
  assert.deepEqual(workBeats([thought('t1'), empty, step('a')]).map((b) => [b.key, b.calls.map((c) => c.id)]), [['t1', ['a']]])
  assert.deepEqual(workBeats([empty, step('a')]).map((b) => [b.key, b.lead]), [['a', null]])
})
