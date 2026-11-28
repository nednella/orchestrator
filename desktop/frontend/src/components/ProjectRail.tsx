import { Plus } from 'lucide-react'
import { useMemo } from 'react'
import type { KeyboardEvent } from 'react'
import { useOrchestrator } from '../OrchestratorContext'
import { RAIL_REM } from '../LayoutContext'
import { tileLabels } from '../projectTile'
import { waitingByProject } from '../threads'
import { ProjectTile } from './ProjectTile'
import { RailButton } from './RailButton'

export function ProjectRail() {
  const { projects, threads, threadTree } = useOrchestrator('projects', 'threads', 'threadTree')
  const waiting = useMemo(() => waitingByProject(threads, threadTree), [threads, threadTree])
  const labels = useMemo(() => tileLabels(projects.map((p) => p.name)), [projects])

  const onKeyDown = (e: KeyboardEvent<HTMLElement>) => {
    const step = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0
    if (step === 0) return
    const items = [...e.currentTarget.querySelectorAll<HTMLElement>('[data-rail-item]')]
    const at = items.indexOf(document.activeElement as HTMLElement)
    if (at < 0) return
    e.preventDefault()
    e.stopPropagation()
    items[(at + step + items.length) % items.length].focus()
  }

  return (
    <nav className="flex flex-none flex-col items-center gap-1 border-r border-line py-2" style={{ width: `${RAIL_REM}rem` }} aria-label="Projects" onKeyDown={onKeyDown}>
      {projects.map((p, i) => (
        <ProjectTile key={p.key} project={p} label={labels[i]} waiting={waiting.get(p.key) ?? 0} />
      ))}
      <RailButton id="add-project" label="Add project…" icon={Plus} />
    </nav>
  )
}
