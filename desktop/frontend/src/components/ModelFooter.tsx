import { Workflow, Zap } from 'lucide-react'
import { effortPick, ultracodeEffort } from '../modelMenu'
import type { Access, ThreadAgent } from '../types'
import { PermissionsMenu } from './PermissionsMenu'
import { SegmentedControl } from './SegmentedControl'

type ModelFooterProps = {
  agent: ThreadAgent | undefined
  effort: string
  fast: boolean
  defaultEffort: string
  access: Access
  accessOff: string
  grants?: boolean
  hasFast: boolean
  hasUltracode: boolean
  onEffort?(effort: string): void
  onFast?(fast: boolean): void
  onAccess(access: Access): void
}

const SPEEDS = [
  { value: 'standard', label: 'Standard' },
  { value: 'fast', label: 'Fast', icon: <Zap size={12} aria-hidden="true" className="flex-none" /> },
]

export function ModelFooter({ agent, effort, fast, defaultEffort, access, accessOff, grants, hasFast, hasUltracode, onEffort, onFast, onAccess }: ModelFooterProps) {
  const ultracode = effort === 'ultracode'
  return (
    <div className="flex flex-none flex-wrap items-center gap-2 border-t border-line bg-[var(--bg-segment)] px-3 py-2">
      {onFast && hasFast && <SegmentedControl label="Speed" variant="track" options={SPEEDS} value={fast ? 'fast' : 'standard'} onChange={(value) => onFast(value === 'fast')} />}
      {hasUltracode && (
        <div className="segments-track">
          <button
            aria-pressed={ultracode}
            disabled={!onEffort}
            title="xhigh effort plus multi-agent workflow orchestration"
            className="inline-flex items-center gap-1.5 disabled:opacity-64"
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => onEffort?.(effortPick(ultracodeEffort(!ultracode), defaultEffort))}
          >
            <Workflow size={12} aria-hidden="true" className="flex-none" />
            Ultracode
          </button>
        </div>
      )}
      <PermissionsMenu agent={agent} access={access} accessOff={accessOff} grants={grants} onAccess={onAccess} />
    </div>
  )
}
