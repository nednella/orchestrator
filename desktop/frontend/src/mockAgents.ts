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

const plain = (provider: string) => (id: string, name: string, levels: string[]) => ({ id: `${provider}/${id}`, name, short: name, full: `${provider}/${id}`, efforts: efforts.filter((e) => levels.includes(e.id)), fast: false })
const agy = plain('agy')
const codex = plain('codex')

// The agents that start again for a change to or from Full access. The Go side keeps this capability to itself.
export const RESTARTS_FOR_FULL = ['claude', 'codex']

// The agents whose tokens have no price.
export const UNPRICED = ['agy', 'codex']

// The agents that tell of a subagent's end in a turn of their own. The Go side keeps this capability to itself.
export const REPORTS_TASKS = ['claude']

// The levels that the agents beside Claude name for their models. Antigravity tells its own only once a session is open.
export const DEFAULT_LEVELS: Record<string, string> = { 'codex/gpt-6-luna': 'medium', 'codex/gpt-5.6-luna': 'low' }

// The agents as the Go side gives them, for the mock and the tests.
export const MOCK_AGENTS: Agent[] = [
  {
    provider: 'claude',
    providerLabel: 'Claude',
    capabilities: { rewindFiles: true, rewindConversation: true, fork: true, fastMode: true, signIn: true, readsUnasked: false },
    models: [
      claude('fable', 'Fable 5.2', 'claude-fable-5-2', true),
      claude('opus', 'Opus 5.6', 'claude-opus-5-6'),
      claude('claude-opus-5-5', 'Opus 5.5', 'claude-opus-5-5', true),
      claude('sonnet', 'Sonnet 5.6', 'claude-sonnet-5-6'),
      claude('claude-sonnet-5-5', 'Sonnet 5.5', 'claude-sonnet-5-5'),
      claude('haiku', 'Haiku 5.5', 'claude-haiku-5-5'),
    ],
  },
  {
    provider: 'agy',
    providerLabel: 'Antigravity',
    capabilities: { rewindFiles: false, rewindConversation: true, fork: true, fastMode: false, signIn: false, readsUnasked: false },
    models: [
      agy('gemini-neon', 'Gemini Neon', ['low', 'medium', 'high', 'xhigh']),
      agy('gemini-carbon', 'Gemini Carbon', ['low', 'medium', 'high']),
      agy('gemini-pro-orchestrator', 'Gemini Pro Orchestrator', []),
      agy('claude-opus-5-5', 'Claude Opus 5.5', ['low', 'medium', 'high']),
    ],
  },
  {
    provider: 'codex',
    providerLabel: 'Codex',
    capabilities: { rewindFiles: false, rewindConversation: true, fork: true, fastMode: false, signIn: false, readsUnasked: true },
    models: [
      codex('gpt-6-luna', 'GPT-6-Luna', ['low', 'medium', 'high', 'xhigh', 'max']),
      codex('gpt-5.6-luna', 'GPT-5.6-Luna', ['low', 'medium', 'high']),
    ],
  },
]

// An agent the front end has no mark and no colour for, as each new one is at first.
export const NEW_AGENT: Agent = {
  provider: 'new',
  providerLabel: 'New Agent',
  capabilities: { rewindFiles: false, rewindConversation: true, fork: true, fastMode: true, signIn: false, readsUnasked: true },
  models: [
    { id: 'new/large', name: 'New Large', short: 'New Large', full: 'new/large', efforts: efforts.slice(0, 4), fast: true },
    { id: 'new/small', name: 'New Small', short: 'New Small', full: 'new/small', efforts: efforts.slice(0, 3), fast: false },
  ],
}
