import type { ConfirmRequest } from './confirmQueue'

// forgetRequest is the confirm of forgetting a project: its threads and settings go, its worktrees and branches stay.
export function forgetRequest(name: string, key: string): Omit<ConfirmRequest, 'id'> {
  return {
    key: `forget:${key}`,
    title: `Forget project "${name}"?`,
    body: ['Its threads and their conversations go, and so do its settings. This cannot be undone. Its worktrees and branches stay.'],
    confirm: 'Forget',
    tone: 'danger',
  }
}
