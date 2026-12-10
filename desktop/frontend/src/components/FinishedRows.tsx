import { ChevronDown } from 'lucide-react'
import { useState } from 'react'
import type { AgentItem } from '../chatTimeline'
import type { Thread } from '../types'
import { AgentRow } from './AgentRow'
import { ChildWorkRow } from './ChildWorkRow'
import { Collapse } from './Collapse'
import { ContextCardRow } from './ContextCardRow'

type FinishedRowsProps = { thread: string; children: Thread[]; agents: AgentItem[] }

// FinishedRows folds the sleeping children and the ended subagents of thread into one row, closed at first. Their rows
// mount only while it is open, since each child row with a worktree reads that worktree's changes.
export function FinishedRows({ thread, children, agents }: FinishedRowsProps) {
  const [open, setOpen] = useState(false)
  const chevron = (
    <span className="flex transition-transform duration-150 motion-reduce:transition-none" style={{ transform: open ? 'none' : 'rotate(-90deg)' }}>
      <ChevronDown size={16} aria-hidden="true" />
    </span>
  )
  return (
    <>
      <ContextCardRow icon={chevron} label={`${children.length + agents.length} finished`} expanded={open} onClick={() => setOpen(!open)} />
      <Collapse open={open}>
        {open && (
          <>
            {children.map((child) => (
              <ChildWorkRow key={child.id} child={child} />
            ))}
            {agents.map((agent) => (
              <AgentRow key={agent.id} thread={thread} agent={agent} />
            ))}
          </>
        )}
      </Collapse>
    </>
  )
}
