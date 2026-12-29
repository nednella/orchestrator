import type { Access, ThreadAgent } from './types'

export const ACCESS_LABEL: Record<Access, string> = {
  read: 'Read',
  supervised: 'Write · Supervised',
  full: 'Write · Full access',
}

// ACCESSES are the access levels, least first, as the access controls offer them, each under its ACCESS_NAME.
export const ACCESSES: Access[] = ['read', 'supervised', 'full']

export const ACCESS_NAME: Record<Access, string> = {
  read: 'Read',
  supervised: 'Supervised',
  full: 'Full access',
}

// newThreadAccess is the access a new thread starts with: the setting, Supervised when it is unset.
export function newThreadAccess(setting: Access | ''): Access {
  return setting || 'supervised'
}

// showsAccessIcon says whether the model chip marks the access: only one other than the default access setting.
export function showsAccessIcon(access: Access, defaultAccess: Access | ''): boolean {
  return access !== newThreadAccess(defaultAccess)
}

// accessHint says what an agent may do with the access, in a sentence without its full stop.
export function accessHint(access: Access, agent?: Pick<ThreadAgent, 'providerLabel' | 'capabilities'>): string {
  const agentLabel = agent?.providerLabel ?? ''
  switch (access) {
    case 'read':
      return `It reads the project and plans; ${agentLabel} asks before it changes anything`
    case 'supervised':
      return agent?.capabilities.readsUnasked ? `Commands that only read run without asking, and your ${agentLabel} allow rules apply; other tools ask in the chat` : `Your ${agentLabel} allow rules apply; other tools ask in the chat`
    case 'full':
      return 'Every tool runs without asking'
  }
}

// ORCHESTRATOR_ACCESS is why an orchestrator's access never changes.
export const ORCHESTRATOR_ACCESS = 'An orchestrator stays Read, and its children’s access is set when it starts'

// changeDisabled is why a thread's access or model cannot change now, "" when it can: a turn keeps what it started with,
// and a change may restart the agent, which would stop the subagents that run.
export function changeDisabled(what: 'access' | 'the model', turnOpen: boolean, pending: boolean, agentsRunning = false): string {
  if (turnOpen || pending) return `Change ${what} when the turn ends`
  return agentsRunning ? `Change ${what} when the subagents end` : ''
}
