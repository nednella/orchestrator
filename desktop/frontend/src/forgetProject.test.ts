import assert from 'node:assert/strict'
import { test } from 'node:test'
import { forgetRequest } from './forgetProject.ts'

test('the confirm says what goes and what stays', () => {
  assert.deepEqual(forgetRequest('api', 'k'), {
    key: 'forget:k',
    title: 'Forget project "api"?',
    body: ['Its threads and their conversations go, and so do its settings. This cannot be undone. Its worktrees and branches stay.'],
    confirm: 'Forget',
    tone: 'danger',
  })
})
