import { ChevronDown } from 'lucide-react'
import { useState } from 'react'
import type { Thread } from '../types'
import { ChildWorkRow } from './ChildWorkRow'
import { Collapse } from './Collapse'
import { ContextCardRow } from './ContextCardRow'

type SleepingChildrenProps = { children: Thread[] }

// SleepingChildren folds a thread's sleeping children into one row, closed at first. Their rows mount only while it is
// open, since each child row with a worktree reads that worktree's changes.
export function SleepingChildren({ children }: SleepingChildrenProps) {
  const [open, setOpen] = useState(false)
  const chevron = (
    <span className="flex transition-transform duration-150 motion-reduce:transition-none" style={{ transform: open ? 'none' : 'rotate(-90deg)' }}>
      <ChevronDown size={16} aria-hidden="true" />
    </span>
  )
  return (
    <>
      <ContextCardRow icon={chevron} label={`${children.length} sleeping`} expanded={open} onClick={() => setOpen(!open)} />
      <Collapse open={open}>{open && children.map((child) => <ChildWorkRow key={child.id} child={child} />)}</Collapse>
    </>
  )
}
