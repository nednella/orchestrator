import { useState } from 'react'
import { useOrchestrator } from '../OrchestratorContext'
import { tileHue, tileLight, tileStyle } from '../projectTile'
import type { Project } from '../types'
import type { Point } from '../useFloatingAt'
import { ProjectMenu } from './ProjectMenu'

type ProjectTileProps = { project: Project; label: string; waiting: number; working: number }

export function ProjectTile({ project, label, waiting, working }: ProjectTileProps) {
  const { project: current, switchProject, report } = useOrchestrator('project', 'switchProject', 'report')
  const [menuAt, setMenuAt] = useState<Point | null>(null)
  const selected = project.key === current?.key
  const needs = selected ? 0 : waiting
  const light = selected ? null : tileLight(waiting, working)
  return (
    <>
      <button
        className="project-tile"
        title={needs > 0 ? `${project.name}, ${needs} waiting` : project.name}
        aria-label={needs > 0 ? `${project.name}, ${needs} waiting` : project.name}
        aria-current={selected ? 'location' : undefined}
        data-selected={selected}
        data-color={project.color}
        data-hue={tileHue(project.color) ?? undefined}
        style={tileStyle(project.color)}
        data-light={light ?? undefined}
        data-rail-item
        onClick={() => report(() => switchProject(project.name, true))}
        onContextMenu={(e) => {
          e.preventDefault()
          setMenuAt({ x: e.clientX, y: e.clientY })
        }}
        onKeyDown={(e) => {
          if (e.key !== 'ContextMenu' && !(e.shiftKey && e.key === 'F10')) return
          e.preventDefault()
          const box = e.currentTarget.getBoundingClientRect()
          setMenuAt({ x: box.left + 12, y: box.bottom })
        }}
      >
        <span className="project-tile-fill" />
        {label}
        {light && <span className="project-tile-light" data-state={light} />}
      </button>
      {menuAt && <ProjectMenu project={project} at={menuAt} onClose={() => setMenuAt(null)} />}
    </>
  )
}
