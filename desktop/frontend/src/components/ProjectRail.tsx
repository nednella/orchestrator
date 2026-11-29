import { Plus } from 'lucide-react'
import { useMemo } from 'react'
import type { KeyboardEvent } from 'react'
import { useOrchestrator } from '../OrchestratorContext'
import { RAIL_REM } from '../LayoutContext'
import { tileLabels } from '../projectTile'
import { projectCounts, stateByProject } from '../threads'
import { ProjectTile } from './ProjectTile'
import { RailButton } from './RailButton'

export function ProjectRail() {
  const { projects, threads, threadTree } = useOrchestrator('projects', 'threads', 'threadTree')
  const waiting = useMemo(() => stateByProject(threads, 'waiting', threadTree), [threads, threadTree])
  const working = useMemo(() => stateByProject(threads, 'working', threadTree), [threads, threadTree])
  const counts = useMemo(() => new Map(projects.map((p) => [p.key, projectCounts(threads, p.key, threadTree)])), [projects, threads, threadTree])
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
        <ProjectTile key={p.key} project={p} label={labels[i]} waiting={waiting.get(p.key) ?? 0} working={working.get(p.key) ?? 0} counts={counts.get(p.key)!} />
      ))}
      <RailButton id="add-project" label="Add project…" icon={Plus} />
    </nav>
  )
}
