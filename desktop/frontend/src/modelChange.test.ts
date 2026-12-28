import assert from 'node:assert/strict'
import { test } from 'node:test'
import { MOCK_AGENTS } from './mockAgents.ts'
import { changeAgentRequest } from './modelChange.ts'

test('the confirm of a change of agent says where the chat goes and what stops', () => {
  assert.deepEqual(changeAgentRequest('Claude', MOCK_AGENTS[1], 'agy/gemini-neon'), {
    title: 'Change from Claude to Antigravity?',
    body: [
      'Antigravity starts a new session on Gemini Neon. It gets this chat as text with its first message, so the chat goes to the company that runs Antigravity.',
      'Background work and servers of this thread stop.',
    ],
    confirm: 'Change',
    tone: 'primary',
  })
})
