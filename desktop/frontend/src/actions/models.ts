import { JUMP_KEYS, jumpToModel } from '../modelJump.ts'
import type { Agent } from '../types'
import type { Action } from './types'

// One action for each model the menu can list, as far as the number keys go; each does nothing while no model menu is open.
export const modelActions = (agents: Agent[]): Action[] =>
  agents
    .flatMap((a) => a.models)
    .slice(0, JUMP_KEYS)
    .map((_, i) => ({
      id: `pick-model-${i + 1}`,
      label: `Pick model ${i + 1} in the open model menu`,
      shortcut: { key: String(i + 1) },
      run: () => jumpToModel(i + 1),
    }))
