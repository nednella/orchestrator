import assert from 'node:assert/strict'
import { test } from 'node:test'
import { ACCESS_LABEL, ACCESS_NAME, accessHint, changeDisabled, newThreadAccess, showsAccessIcon } from './access.ts'

const agent = (providerLabel: string, readsUnasked = false) => ({ providerLabel, capabilities: { rewindFiles: false, rewindConversation: false, fork: false, fastMode: false, signIn: false, readsUnasked } })

test('labels', () => {
  assert.deepEqual(ACCESS_LABEL, { read: 'Read', supervised: 'Write · Supervised', full: 'Write · Full access' })
  assert.deepEqual(ACCESS_NAME, { read: 'Read', supervised: 'Supervised', full: 'Full access' })
  assert.equal(accessHint('supervised', agent('Claude')), 'Commands and edits ask in the chat, unless your Claude settings allow them')
  assert.equal(accessHint('read', agent('Claude')), 'It reads and plans, and changes nothing in the project that you did not allow')
  assert.equal(accessHint('full', agent('Claude')), 'Every tool runs without asking')
})

test('Supervised says that an agent runs commands that only read unasked', () => {
  assert.equal(accessHint('supervised', agent('Other', true)), 'Commands that only read run without asking; other commands and edits ask in the chat, unless your Other settings allow them')
  assert.equal(accessHint('read', agent('Other', true)), accessHint('read', agent('Other')))
})

test('an unset default access is Supervised', () => {
  assert.equal(newThreadAccess(''), 'supervised')
  assert.equal(newThreadAccess('full'), 'full')
})

test('no access icon at the default', () => {
  assert.equal(showsAccessIcon('supervised', ''), false, 'the default is Supervised when unset')
  assert.equal(showsAccessIcon('read', 'read'), false)
  assert.equal(showsAccessIcon('full', 'full'), false)
})

test('an icon when the access differs from the default', () => {
  assert.equal(showsAccessIcon('read', ''), true)
  assert.equal(showsAccessIcon('full', ''), true)
  assert.equal(showsAccessIcon('supervised', 'read'), true)
  assert.equal(showsAccessIcon('supervised', 'full'), true)
})

test('changeDisabled during a turn and an approval', () => {
  assert.equal(changeDisabled('access', false, false), '')
  assert.equal(changeDisabled('access', true, false), 'Change access when the turn ends')
  assert.equal(changeDisabled('access', false, true), 'Change access when the turn ends')
  assert.equal(changeDisabled('access', true, true), 'Change access when the turn ends')
  assert.equal(changeDisabled('access', false, false, true), 'Change access when the subagents end', 'a change restarts Claude, which stops them')
  assert.equal(changeDisabled('the model', true, false), 'Change the model when the turn ends')
})
