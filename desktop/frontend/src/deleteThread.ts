import type { ConfirmRequest } from './confirmQueue'
import type { DeletePlan, Thread } from './types'

// deleteRequest is the confirm of a thread's delete: a live thread is stopped first, its conversation and row go, its
// branch stays unless it is an empty one that goes with the worktree, its asleep descendants go with it, and the box
// offers the worktrees the delete may take, ticked, or unticked with the reason under it when a check already keeps one.
export function deleteRequest({ title, branch, state }: Pick<Thread, 'title' | 'branch' | 'state'>, plan: DeletePlan): Omit<ConfirmRequest, 'id'> {
  const what = [state === 'settled' ? '' : 'This stops the thread first.', 'Its conversation goes, and so does its row. This cannot be undone.', branch ? (plan.branchGoes ? `The branch ${branch} has no commits, so it goes with the worktree.` : `The branch ${branch} stays.`) : '']
  const children = plan.children.length > 0
  return {
    title: `Delete thread "${title}"?`,
    body: [what.filter(Boolean).join(' '), ...(children ? ['Its asleep children go too:'] : [])],
    ...(children ? { list: plan.children } : {}),
    ...(plan.worktrees > 0 ? { checkbox: { label: plan.worktrees === 1 ? 'Also delete its worktree' : `Also delete its ${plan.worktrees} worktrees`, ...(plan.kept ? { hint: plan.kept } : {}), checked: !plan.kept } } : {}),
    confirm: 'Delete',
    tone: 'danger',
  }
}
