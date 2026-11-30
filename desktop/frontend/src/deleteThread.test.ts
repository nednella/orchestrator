import assert from 'node:assert/strict'
import { test } from 'node:test'
import { deleteRequest } from './deleteThread.ts'

const asleep = { title: '#7 work', branch: 'issue-7', state: 'settled' as const }
const none = { worktrees: 0, children: [], kept: '', refused: '', branchGoes: '' as const }

test('the body names the branch that stays', () => {
  const r = deleteRequest(asleep, none)
  assert.equal(r.title, 'Delete thread "#7 work"?')
  assert.deepEqual(r.body, ['Its conversation goes, and so does its row. This cannot be undone. The branch issue-7 stays.'])
  assert.equal(r.confirm, 'Delete')
  assert.equal(r.tone, 'danger')
})

test('no branch sentence without a branch', () => {
  assert.deepEqual(deleteRequest({ ...asleep, branch: '' }, none).body, ['Its conversation goes, and so does its row. This cannot be undone.'])
})

test('a live thread is stopped first', () => {
  assert.deepEqual(deleteRequest({ ...asleep, state: 'idle' }, none).body, ['This stops the thread first. Its conversation goes, and so does its row. This cannot be undone. The branch issue-7 stays.'])
})

test('asleep children are listed', () => {
  const r = deleteRequest(asleep, { ...none, children: ['Builder', 'Tester'] })
  assert.equal(r.body?.at(-1), 'Its asleep children go too:')
  assert.deepEqual(r.list, ['Builder', 'Tester'])
  assert.equal(deleteRequest(asleep, none).list, undefined)
})

test('the box shows only when worktrees may go, unticked', () => {
  assert.equal(deleteRequest(asleep, none).checkbox, undefined)
  assert.deepEqual(deleteRequest(asleep, { ...none, worktrees: 1 }).checkbox, { label: 'Also delete its worktree', checked: true })
  assert.deepEqual(deleteRequest(asleep, { ...none, worktrees: 3 }).checkbox, { label: 'Also delete its 3 worktrees', checked: true })
})

test('a worktree a check keeps starts unticked with the reason under the box', () => {
  const kept = 'Thread 7 keeps its worktree: the worktree of issue-7 has uncommitted changes'
  assert.deepEqual(deleteRequest(asleep, { ...none, worktrees: 1, kept }).checkbox, { label: 'Also delete its worktree', hint: kept, checked: false })
})

test('an empty branch that goes with the worktree is named on the box, not in the body', () => {
  const thread = { ...asleep, branch: 'thread-k3x9q2ab' }
  const one = deleteRequest(thread, { ...none, worktrees: 1, branchGoes: 'worktree' as const })
  assert.deepEqual(one.body, ['Its conversation goes, and so does its row. This cannot be undone.'])
  assert.deepEqual(one.checkbox, { label: 'Also delete its worktree and its empty branch thread-k3x9q2ab', checked: true })
  assert.deepEqual(deleteRequest(thread, { ...none, worktrees: 3, branchGoes: 'worktree' as const }).checkbox, { label: 'Also delete its 3 worktrees and its empty branch thread-k3x9q2ab', checked: true })
  const stays = deleteRequest(thread, { ...none, worktrees: 1 })
  assert.deepEqual(stays.body, ['Its conversation goes, and so does its row. This cannot be undone. The branch thread-k3x9q2ab stays.'])
  assert.deepEqual(stays.checkbox, { label: 'Also delete its worktree', checked: true })
})

test('an empty branch whose worktree went already goes too', () => {
  const thread = { ...asleep, branch: 'thread-k3x9q2ab' }
  assert.deepEqual(deleteRequest(thread, { ...none, branchGoes: 'thread' as const }).body, ['Its conversation goes, and so does its row. This cannot be undone. The branch thread-k3x9q2ab has no commits, so it goes too.'])
})
