import type { ConfirmRequest } from './confirmQueue'
import type { DeletePlan, Thread } from './types'

// deleteRequest is the confirm of a thread's delete: a live thread is stopped first, its conversation and row go, its
// branch stays unless it is an empty one that goes, its asleep descendants go with it, and the box offers the worktrees
// the delete may take, ticked, or unticked with the reason under it when a check already keeps one. An empty branch that
// goes only with the worktrees is named on the box, so the confirm holds whether it is ticked or not.
export function deleteRequest({ title, branch, state }: Pick<Thread, 'title' | 'branch' | 'state'>, plan: DeletePlan): Omit<ConfirmRequest, 'id'> {
  const what = [state === 'settled' ? '' : 'This stops the thread first.', 'Its conversation goes, and so does its row. This cannot be undone.', branchSentence(branch, plan.branchGoes)]
  const children = plan.children.length > 0
  return {
    title: `Delete thread "${title}"?`,
    body: [what.filter(Boolean).join(' '), ...(children ? ['Its asleep children go too:'] : [])],
    ...(children ? { list: plan.children } : {}),
    ...(plan.worktrees > 0 ? { checkbox: { label: worktreesLabel(plan.worktrees, plan.branchGoes === 'worktree' ? branch : ''), ...(plan.kept ? { hint: plan.kept } : {}), checked: !plan.kept } } : {}),
    confirm: 'Delete',
    tone: 'danger',
  }
}

// worktreesLabel is the box's label, naming the empty branch that goes with the worktrees, if any.
function worktreesLabel(worktrees: number, emptyBranch: string): string {
  const label = worktrees === 1 ? 'Also delete its worktree' : `Also delete its ${worktrees} worktrees`
  return emptyBranch ? `${label} and its empty branch ${emptyBranch}` : label
}

// branchSentence says what the delete does to the thread's branch, '' when it has none or the box says it.
function branchSentence(branch: string, goes: DeletePlan['branchGoes']): string {
  if (!branch || goes === 'worktree') return ''
  if (goes === 'thread') return `The branch ${branch} has no commits, so it goes too.`
  return `The branch ${branch} stays.`
}
