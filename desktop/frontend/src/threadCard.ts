import { gigabytes } from './memory.ts'
import { threadSpend, tokenCount } from './spend.ts'
import type { PR, Thread } from './types.ts'

export type CardIcon = 'machine' | 'git-branch' | 'git-pull-request' | 'git-pull-request-draft' | 'git-merge' | 'git-pull-request-closed' | 'circle-dot'

// One row of the machine line's table: a figure of the thread's, with what it is out of in detail.
export type CardStat = { label: 'Cost' | 'Tokens' | 'Memory'; value: string; detail?: string }

// One line of the hover card. Only the model line has a provider, whose mark it shows in place of an icon, and it carries the agent's own model and effort ids, which the card names.
export type CardLine = { key: 'machine' | 'branch' | 'pr' | 'issue' | 'model'; icon?: CardIcon; provider?: string; color?: string; text: string; detail?: string; stats?: CardStat[] }

const BRANCH_MAX = 32

const PR_LOOK: Record<PR['state'], { icon: CardIcon; color: string; word: string }> = {
  open: { icon: 'git-pull-request', color: 'var(--pr-open)', word: 'Open' },
  draft: { icon: 'git-pull-request-draft', color: 'var(--pr-draft)', word: 'Draft' },
  merged: { icon: 'git-merge', color: 'var(--pr-merged)', word: 'Merged' },
  closed: { icon: 'git-pull-request-closed', color: 'var(--pr-closed)', word: 'Closed' },
}

// middleTruncate keeps the start and the end of text and puts … between them when it is longer than max characters.
export function middleTruncate(text: string, max: number): string {
  const chars = Array.from(text)
  if (chars.length <= max) return text
  if (max <= 0) return ''
  const keep = Math.max(max - 1, 0)
  const head = Math.ceil(keep / 2)
  return `${chars.slice(0, head).join('')}…${chars.slice(chars.length - (keep - head)).join('')}`
}

// threadCardLines is what the hover card shows besides the title, in this order and each only with a value. The machine
// line carries the thread's cost, its tokens and its memory, out of the machine's when that is known.
export function threadCardLines(s: Thread, machine: string, issueTitle: string, machineMemory = 0): CardLine[] {
  const lines: CardLine[] = []
  const stats: CardStat[] = []
  const spend = threadSpend(s)
  if (spend) stats.push({ label: 'Cost', value: spend })
  if (s.tokens > 0) stats.push({ label: 'Tokens', value: tokenCount(s.tokens) })
  if (s.memory > 0) stats.push({ label: 'Memory', value: gigabytes(s.memory), ...(machineMemory > 0 ? { detail: `of ${gigabytes(machineMemory, 0)}` } : {}) })
  if (machine || stats.length > 0) lines.push({ key: 'machine', icon: 'machine', text: machine, ...(stats.length > 0 ? { stats } : {}) })
  if (s.model || s.effort) lines.push({ key: 'model', provider: s.provider, text: s.model, detail: s.effort })
  if (s.branch) lines.push({ key: 'branch', icon: 'git-branch', text: middleTruncate(s.branch, BRANCH_MAX) })
  if (s.pr) {
    const look = PR_LOOK[s.pr.state]
    lines.push({ key: 'pr', icon: look.icon, color: look.color, text: s.pr.title ? `#${s.pr.number} ${s.pr.title}` : `#${s.pr.number}`, detail: look.word })
  }
  if (s.issue > 0) lines.push({ key: 'issue', icon: 'circle-dot', color: 'var(--pr-open)', text: issueTitle ? `#${s.issue} ${issueTitle}` : `#${s.issue}` })
  return lines
}
