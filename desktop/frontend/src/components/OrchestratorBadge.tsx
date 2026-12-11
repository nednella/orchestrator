import { Network } from 'lucide-react'

// OrchestratorBadge marks an orchestrator. Compact shows the icon alone, as a sidebar row has room for.
type OrchestratorBadgeProps = { compact?: boolean }

export function OrchestratorBadge({ compact = false }: OrchestratorBadgeProps) {
  return (
    <span className="relative z-[1] inline-flex h-[1.125rem] flex-none cursor-default items-center gap-1 rounded-sm bg-(--bg-orchestrator-badge) px-1 text-label text-(--orchestrator)" title={compact ? 'Orchestrator' : undefined} aria-label={compact ? 'Orchestrator' : undefined} role={compact ? 'img' : undefined}>
      <Network size={11} aria-hidden="true" />
      {!compact && 'Orchestrator'}
    </span>
  )
}
