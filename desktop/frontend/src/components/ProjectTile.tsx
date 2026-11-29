import { useState } from 'react'
import { useOrchestrator } from '../OrchestratorContext'
import { tileAriaLabel, tileHue, tileLight, tileStyle } from '../projectTile'
import type { Project, State } from '../types'
import { useDelayedTip } from '../useDelayedTip'
import type { Point } from '../useFloatingAt'
import { ProjectCard } from './ProjectCard'
import { ProjectMenu } from './ProjectMenu'

type ProjectTileProps = { project: Project; label: string; waiting: number; working: number; counts: Record<State, number> }

export function ProjectTile({ project, label, waiting, working, counts }: ProjectTileProps) {
  const { project: current, switchProject, report } = useOrchestrator('project', 'switchProject', 'report')
  const [menuAt, setMenuAt] = useState<Point | null>(null)
  // The hue the menu's Custom strip shows while it moves, over the colour the project had then; a saved colour ends it.
  const [preview, setPreview] = useState<{ over: string; color: string } | null>(null)
  const color = preview?.over === project.color ? preview.color : project.color
  const { anchor, tipHandlers } = useDelayedTip()
  const selected = project.key === current?.key
  const light = selected ? null : tileLight(waiting, working)
  return (
    <>
      <button
        className="project-tile"
        aria-label={tileAriaLabel(project.name, counts)}
        aria-current={selected ? 'location' : undefined}
        data-selected={selected}
        data-color={color}
        data-hue={tileHue(color) ?? undefined}
        style={tileStyle(color)}
        data-light={light ?? undefined}
        data-rail-item
        {...tipHandlers}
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
      {anchor && !menuAt && <ProjectCard anchor={anchor} project={project} label={label} counts={counts} />}
      {menuAt && (
        <ProjectMenu
          project={project}
          color={color}
          at={menuAt}
          onPreview={(next) => setPreview({ over: project.color, color: next })}
          onClose={() => {
            setMenuAt(null)
            setPreview(null)
          }}
        />
      )}
    </>
  )
}
