import { useOrchestrator, useLatestOrchestrator } from '../OrchestratorContext'
import { api } from '../api'
import { confirmDelete } from '../confirm'
import type { Thread } from '../types'
import type { Point } from '../useFloatingAt'
import { ContextMenu } from './ContextMenu'

// onShowInChat is given where the menu opens from the parent's context card, to show the child's card in the parent's chat.
type ChildMenuProps = { child: Thread; at: Point; onClose(): void; onShowInChat?(): void }

// ChildMenu is the right-click menu of a delegated child, wherever its row shows.
export function ChildMenu({ child, at, onClose, onShowInChat }: ChildMenuProps) {
  const a = useOrchestrator('select', 'settleThread', 'wakeThread', 'deleteThread', 'report')
  const latest = useLatestOrchestrator()
  const working = child.state === 'working' || child.state === 'waiting'
  const asleep = child.state === 'settled'
  return (
    <ContextMenu
      label={`Actions for ${child.title}`}
      at={at}
      onClose={onClose}
      items={[
        { label: 'Open', run: () => a.select(child.id) },
        onShowInChat !== undefined && { label: 'Show in chat', run: onShowInChat },
        working && { label: 'Stop', run: () => a.report(() => api.chatInterrupt(child.id)) },
        asleep && { label: 'Wake', separated: true, run: () => a.report(() => a.wakeThread(child.id)) },
        !asleep && { label: 'Sleep', danger: true, separated: true, run: () => a.report(() => a.settleThread(child.id)) },
        { label: 'Delete', danger: true, run: () => a.report(() => confirmDelete(child, () => latest().threads, a.deleteThread)) },
      ]}
    />
  )
}
