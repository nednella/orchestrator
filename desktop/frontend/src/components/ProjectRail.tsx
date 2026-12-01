import { Plus } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import type { KeyboardEvent } from 'react'
import { useOrchestrator } from '../OrchestratorContext'
import { RAIL_REM } from '../LayoutContext'
import { tileLabels } from '../projectTile'
import { projectCounts, stateByProject } from '../threads'
import { ProjectTile } from './ProjectTile'
import { RailButton } from './RailButton'

export function ProjectRail() {
  const { project, projects, threads, threadTree, switchProject, report } = useOrchestrator('project', 'projects', 'threads', 'threadTree', 'switchProject', 'report')
  // The tile clicked shows as current at once; the project it opens comes once the app has switched to it.
  const [clicked, setClicked] = useState<string | null>(null)
  const current = project?.key
  useEffect(() => setClicked(null), [current])
  const waiting = useMemo(() => stateByProject(threads, 'waiting', threadTree), [threads, threadTree])
  const working = useMemo(() => stateByProject(threads, 'working', threadTree), [threads, threadTree])
  const counts = useMemo(() => new Map(projects.map((p) => [p.key, projectCounts(threads, p.key, threadTree)])), [projects, threads, threadTree])
  const labels = useMemo(() => tileLabels(projects.map((p) => p.name)), [projects])

  const open = (key: string, name: string) => {
    setClicked(key)
    report(() =>
      switchProject(name, true).catch((err) => {
        setClicked(null)
        throw err
      }),
    )
  }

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
        <ProjectTile
          key={p.key}
          project={p}
          label={labels[i]}
          selected={p.key === (clicked ?? current)}
          waiting={waiting.get(p.key) ?? 0}
          working={working.get(p.key) ?? 0}
          counts={counts.get(p.key)!}
          onOpen={() => open(p.key, p.name)}
        />
      ))}
      <RailButton id="add-project" label="Add project…" icon={Plus} />
    </nav>
  )
}
