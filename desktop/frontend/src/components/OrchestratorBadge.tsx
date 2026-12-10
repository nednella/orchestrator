import { Network } from 'lucide-react'
import { ACCESS_NAME } from '../access'
import type { Access } from '../types'

// OrchestratorBadge marks an orchestrator: a Read thread that plans the owner's task and delegates it to children of up
// to grant access. Compact shows the icon alone, as a sidebar row has room for.
type OrchestratorBadgeProps = { grant: Access; compact?: boolean }

export function OrchestratorBadge({ grant, compact = false }: OrchestratorBadgeProps) {
  const title = `Orchestrator: it plans and delegates, and its children get up to ${ACCESS_NAME[grant]} access`
  return (
    <span className="relative z-[1] inline-flex h-[1.125rem] flex-none cursor-default items-center gap-1 rounded-sm bg-(--bg-key-badge) px-1 text-label text-soft" title={title} aria-label={compact ? 'Orchestrator' : undefined} role={compact ? 'img' : undefined}>
      <Network size={11} aria-hidden="true" />
      {!compact && 'Orchestrator'}
    </span>
  )
}
