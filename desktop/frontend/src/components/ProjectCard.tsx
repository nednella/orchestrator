import { useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { tileHue, tileStyle } from '../projectTile'
import { STATE_LABEL } from '../stateMeta'
import type { Project, State } from '../types'

const EDGE_PX = 4
const GAP_PX = 16
const STATES: State[] = ['waiting', 'working', 'idle', 'settled']

type ProjectCardProps = { anchor: DOMRect; project: Project; label: string; counts: Record<State, number> }

// ProjectCard shows a project's thread counts to the right of its tile, top-aligned with it and kept inside the window.
export function ProjectCard({ anchor, project, label, counts }: ProjectCardProps) {
  const card = useRef<HTMLDivElement>(null)
  const [place, setPlace] = useState<{ left: number; top: number } | null>(null)

  useLayoutEffect(() => {
    const el = card.current
    if (!el) return
    const { width, height } = el.getBoundingClientRect()
    const left = Math.max(EDGE_PX, Math.min(anchor.right + GAP_PX, window.innerWidth - width - EDGE_PX))
    const top = Math.max(EDGE_PX, Math.min(anchor.top, window.innerHeight - height - EDGE_PX))
    setPlace({ left, top })
  }, [anchor, counts])

  const shown = STATES.filter((state) => counts[state] > 0)
  return createPortal(
    <div
      ref={card}
      aria-hidden="true"
      className="pointer-events-none fixed min-w-44 overflow-hidden rounded-lg bg-[var(--bg-glass)] text-small shadow-[var(--shadow-tip)] backdrop-blur-[16px] backdrop-saturate-[1.08]"
      style={{ zIndex: 'var(--z-tip)', ...(place ?? { left: anchor.right + GAP_PX, top: anchor.top, opacity: 0 }) }}
    >
      <div className="flex items-center gap-2 border-b border-line px-2.5 py-[7px]">
        <span className="project-tile" data-size="small" data-color={project.color} data-hue={tileHue(project.color) ?? undefined} style={tileStyle(project.color)}>
          <span className="project-tile-fill" />
          {label}
        </span>
        <span className="text-[0.8125rem] font-semibold text-ink">{project.name}</span>
      </div>
      <div className="px-2.5 pt-1.5 pb-2">
        {shown.length === 0 && <div className="py-px text-soft">No threads</div>}
        {shown.map((state) => (
          <div key={state} className="flex items-center gap-[7px] py-px text-soft">
            <span className="dot" data-state={state} />
            {STATE_LABEL[state]}
            <span className={`ml-auto rounded-full px-[7px] text-label leading-[17px] tabular-nums ${state === 'waiting' ? 'bg-(--bg-count-waiting) text-waiting' : 'bg-(--bg-key-badge) text-ink'}`}>{counts[state]}</span>
          </div>
        ))}
      </div>
    </div>,
    document.body,
  )
}
