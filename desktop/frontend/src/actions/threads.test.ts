import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { Orchestrator } from '../OrchestratorContext.tsx'
import type { Layout } from '../LayoutContext.tsx'
import type { Thread } from '../types.ts'
import { OPEN_IN_EDITOR_LABEL, threadActions } from './threads.ts'

const thread = { id: 'shop/aaaaaaaa', n: 1, title: 'Fix cart' } as Thread

function openAction(current: Thread | undefined, opened: string[]) {
  const a = { openInEditor: async (id: string) => void opened.push(id) } as unknown as Orchestrator
  return threadActions({ a, layout: {} as Layout, current }).find((x) => x.id === 'open-in-editor')
}

test('the registry has Open in VS Code, which opens the selected thread by its id', async () => {
  const opened: string[] = []
  const action = openAction(thread, opened)
  assert.equal(action?.label, OPEN_IN_EDITOR_LABEL)
  await action?.run()
  assert.deepEqual(opened, [thread.id])
})

test('Open in VS Code with no thread selected rejects with a sentence and opens nothing', async () => {
  const opened: string[] = []
  const failure = await Promise.resolve(openAction(undefined, opened)?.run()).then(
    () => '',
    (e: unknown) => String(e),
  )
  assert.equal(failure, 'Select a thread first')
  assert.deepEqual(opened, [])
})

function pinAction(current: Thread, threads: Thread[], calls: string[]) {
  const a = {
    threads,
    pinThread: async (id: string, order: string) => void calls.push(`pin ${id} ${order}`),
    unpinThread: async (id: string) => void calls.push(`unpin ${id}`),
  } as unknown as Orchestrator
  return threadActions({ a, layout: {} as Layout, current }).find((x) => x.id === 'pin-thread')
}

const row = (id: string, over: Partial<Thread> = {}) => ({ id, project: 'shop', parent: '', pin: '', ...over }) as Thread

test('Pin thread pins the selected thread above the pins of its project', async () => {
  const calls: string[] = []
  const current = row('shop/aaaaaaaa')
  const threads = [current, row('shop/bbbbbbbb', { pin: 'n' }), row('cafe/cccccccc', { project: 'cafe', pin: 'c' })]
  const action = pinAction(current, threads, calls)
  assert.equal(action?.label, 'Pin thread')
  await action?.run()
  assert.deepEqual(calls, ['pin shop/aaaaaaaa h'], "above n, and not above the other project's c")
})

test('Unpin thread unpins a pinned thread', async () => {
  const calls: string[] = []
  const current = row('shop/aaaaaaaa', { pin: 'n' })
  const action = pinAction(current, [current], calls)
  assert.equal(action?.label, 'Unpin thread')
  await action?.run()
  assert.deepEqual(calls, ['unpin shop/aaaaaaaa'])
})

test('a child that shows in its parent cannot be pinned', async () => {
  const calls: string[] = []
  const parent = row('shop/aaaaaaaa')
  const child = row('shop/bbbbbbbb', { parent: parent.id })
  const failure = await Promise.resolve(pinAction(child, [parent, child], calls)?.run()).then(
    () => '',
    (e: unknown) => String(e),
  )
  assert.equal(failure, 'A child thread shows in its parent, so it cannot be pinned')
  assert.deepEqual(calls, [])
})
