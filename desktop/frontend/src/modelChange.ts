import type { ConfirmRequest } from './confirmQueue'
import { modelName } from './model.ts'
import type { Agent } from './types'

// changeAgentRequest is the confirm of a change of the thread's agent from the one named, to the model of another.
export function changeAgentRequest(from: string, to: Agent, model: string): Omit<ConfirmRequest, 'id'> {
  return {
    title: `Change from ${from} to ${to.providerLabel}?`,
    body: [
      `${to.providerLabel} starts a new session on ${modelName(to, model)}. It gets this chat as text with its first message, so the chat goes to the company that runs ${to.providerLabel}.`,
      'Background work and servers of this thread stop.',
    ],
    confirm: 'Change',
    tone: 'primary',
  }
}
