import { Bot, ExternalLink } from 'lucide-react'
import { useState } from 'react'
import { useOrchestrator, useOrchestratorSelector } from '../OrchestratorContext'
import { changesTip, childWork } from '../contextCard'
import { closeCardPopover } from '../contextCardOpen'
import { PR_ICON } from '../prState'
import { STATE_LABEL } from '../stateMeta'
import type { Changes, Thread } from '../types'
import { useShowInChat } from '../useChatJump'
import type { Point } from '../useFloatingAt'
import { ChecksMark } from './ChecksMark'
import { ChildMenu } from './ChildMenu'
import { ContextCardRow } from './ContextCardRow'

type ChildRowProps = { child: Thread; changes: Changes | null }

const CHIP = 'flex h-5 items-center gap-1 rounded-[6px] bg-(--bg-segment) px-1.5 text-small text-soft'

// ChildRow is a delegated child in its parent's context card. A click opens the child, but on a child that waits on an
// approval it shows the approval in the parent's chat, where the owner answers it and stays in the parent.
export function ChildRow({ child, changes }: ChildRowProps) {
  const a = useOrchestrator('select', 'report', 'openPR')
  const pending = useOrchestratorSelector((s) => s.pending[child.id])
  const showInChat = useShowInChat()
  const [menuAt, setMenuAt] = useState<Point | null>(null)
  const { step, question, pr } = childWork(child, pending)
  const asks = question !== '' && pending !== undefined
  const prChip = pr && { pr, Icon: PR_ICON[pr.state] }
  const showChanges = changes !== null && changes.base !== ''
  const below =
    prChip || showChanges ? (
      <>
        {prChip && (
          <button
            className={`${CHIP} hover:bg-(--bg-segment-on)`}
            title={`Open PR #${prChip.pr.number} on GitHub`}
            onClick={() => {
              closeCardPopover()
              a.report(() => a.openPR(child))
            }}
          >
            <prChip.Icon size={12} color={`var(--pr-${prChip.pr.state})`} aria-hidden="true" />
            <span>#{prChip.pr.number}</span>
            <ChecksMark checks={prChip.pr.checks} />
            <ExternalLink size={12} aria-hidden="true" />
          </button>
        )}
        {showChanges && (
          <span className={CHIP} title={changesTip(changes.base)}>
            <span className="text-(--diff-added)">+{changes.added}</span>
            <span className="text-(--diff-removed)">−{changes.removed}</span>
          </span>
        )}
      </>
    ) : undefined
  return (
    <>
      <ContextCardRow
        icon={<Bot size={16} aria-hidden="true" />}
        dot={child.state}
        label={child.title}
        end={STATE_LABEL[child.state]}
        meta={question !== '' ? <span className="line-clamp-2">{question}</span> : step !== '' ? <span className="truncate">{step}</span> : undefined}
        below={below}
        title={asks ? 'Answer it in this chat' : undefined}
        onClick={() => (asks ? showInChat({ thread: child.parent, child: child.id, to: 'ask' }) : a.select(child.id))}
        onContextMenu={(e) => {
          e.preventDefault()
          setMenuAt({ x: e.clientX, y: e.clientY })
        }}
      />
      {menuAt && <ChildMenu child={child} at={menuAt} onClose={() => setMenuAt(null)} onShowInChat={() => showInChat({ thread: child.parent, child: child.id, to: 'card' })} />}
    </>
  )
}
