import assert from 'node:assert/strict'
import { test } from 'node:test'
import { authCommand, authCommands, authFailed, loginRunning, refusedCommand } from './auth.ts'

test('/login and /logout are read whatever their case or spacing', () => {
  assert.equal(authCommand('/login'), 'login')
  assert.equal(authCommand('  /LOGOUT \n'), 'logout')
})

test('a message that is not exactly the command goes to Claude', () => {
  for (const text of ['', 'login', 'please /login', '/loginx', '/login now', '/logout\nand more']) {
    assert.equal(authCommand(text), null, text)
  }
})

test('the slash menu lists both commands', () => {
  assert.deepEqual(authCommands().map((c) => c.name), ['login', 'logout'])
})

test('only authentication_failed marks a signed-out turn', () => {
  assert.equal(authFailed('authentication_failed'), true)
  assert.equal(authFailed('rate_limit'), false)
  assert.equal(authFailed(undefined), false)
})

test('a reply that is only the refusal names the command', () => {
  assert.equal(refusedCommand("/login isn't available in this environment."), 'login')
  assert.equal(refusedCommand(" /mcp isn't available in this environment.\n"), 'mcp')
  assert.equal(refusedCommand('/plugin:install isn’t available in this environment.'), 'plugin:install')
})

test('a reply that says more than the refusal names no command', () => {
  assert.equal(refusedCommand("I ran /login and it isn't available in this environment."), '')
  assert.equal(refusedCommand("/login isn't available in this environment. Try again."), '')
  assert.equal(refusedCommand('Done'), '')
})

test('a sign-in runs while it starts or waits', () => {
  assert.equal(loginRunning(null), false)
  assert.equal(loginRunning({ state: 'starting', url: '', error: '' }), true)
  assert.equal(loginRunning({ state: 'waiting', url: 'u', error: '' }), true)
  assert.equal(loginRunning({ state: 'done', url: '', error: '' }), false)
  assert.equal(loginRunning({ state: 'failed', url: '', error: 'x' }), false)
})
