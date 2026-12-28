import type { Agent } from './types'

const efforts = [
  { id: 'low', label: 'Low' },
  { id: 'medium', label: 'Medium' },
  { id: 'high', label: 'High' },
  { id: 'xhigh', label: 'Extra High' },
  { id: 'max', label: 'Max' },
  { id: 'ultracode', label: 'Ultracode' },
]

const claude = (id: string, short: string, full: string, fast = false) => ({ id, name: `Claude ${short}`, short, full, efforts, fast })

// The agents as the Go side gives them, for the mock and the tests.
export const MOCK_AGENTS: Agent[] = [
  {
    provider: 'claude',
    providerLabel: 'Claude',
    capabilities: { rewindFiles: true, rewindConversation: true, fork: true, fastMode: true, signIn: true },
    models: [
      claude('fable', 'Fable 5.2', 'claude-fable-5-2', true),
      claude('opus', 'Opus 5.6', 'claude-opus-5-6'),
      claude('claude-opus-5-5', 'Opus 5.5', 'claude-opus-5-5', true),
      claude('sonnet', 'Sonnet 5.6', 'claude-sonnet-5-6'),
      claude('claude-sonnet-5-5', 'Sonnet 5.5', 'claude-sonnet-5-5'),
      claude('haiku', 'Haiku 5.5', 'claude-haiku-5-5'),
    ],
  },
]
