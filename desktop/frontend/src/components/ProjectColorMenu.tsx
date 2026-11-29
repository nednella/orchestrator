import { Shuffle } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { KeyboardEvent } from 'react'
import { PROJECT_COLORS, swatchStep, tileHue, tileStyle } from '../projectTile'
import { sentenceCase } from '../sentenceCase'
import type { Project } from '../types'
import type { SubmenuProps } from './ContextMenu'

type ProjectColorMenuProps = SubmenuProps & { project: Project; used: string[]; onPreview(color: string): void; onPick(color: string): void }

// The hue the Custom strip starts at for a grey or no colour.
const START_HUE = 220

// ProjectColorMenu is the submenu of a project's colours: a swatch for each, the project's own ringed and those other
// projects use marked; the Custom strip, a hue of the owner's own at the swatches' brightness, which the tile follows
// as it moves and which saves the hue when let go; and Random, which picks a colour no project uses.
export function ProjectColorMenu({ project, used, focus, onPreview, onPick, onDone, onBack }: ProjectColorMenuProps) {
  const menu = useRef<HTMLDivElement>(null)
  const strip = useRef<HTMLInputElement>(null)
  const [hue, setHue] = useState(() => tileHue(project.color) ?? START_HUE)
  const sent = useRef(project.color)
  const items = () => [...(menu.current?.querySelectorAll<HTMLElement>('[data-swatch]') ?? [])]

  useEffect(() => {
    if (!focus) return
    const all = items()
    ;(all[PROJECT_COLORS.indexOf(project.color)] ?? (tileHue(project.color) === null ? all[0] : strip.current))?.focus()
  }, [focus, project.color])

  useEffect(() => {
    if (project.color === sent.current) return
    sent.current = project.color
    setHue(tileHue(project.color) ?? START_HUE)
  }, [project.color])

  // The strip saves on the native change event, which fires when the drag ends or a key moves it, not at each step.
  useEffect(() => {
    const el = strip.current
    const save = () => {
      sent.current = el?.value ?? ''
      onPick(sent.current)
    }
    el?.addEventListener('change', save)
    return () => el?.removeEventListener('change', save)
  }, [onPick])

  const pick = (color: string) => {
    onDone()
    onPick(color)
  }

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const all = items()
    const at = all.indexOf(document.activeElement as HTMLElement)
    if (e.key === 'Enter' && e.target === strip.current) {
      e.preventDefault()
      onDone()
      return
    }
    const to = swatchStep(Math.max(at, 0), e.key)
    if (to === null) return
    e.preventDefault()
    e.stopPropagation()
    if (at < 0) all[0]?.focus()
    else if (to === 'back') onBack()
    else all[to]?.focus()
  }

  return (
    <div ref={menu} role="menu" aria-label={`Colour of ${project.name}`} onKeyDown={onKeyDown}>
      <div className="grid grid-cols-[repeat(5,22px)] gap-[7px] px-[9px] pt-1.5 pb-2.5">
        {PROJECT_COLORS.map((color) => (
          <button
            key={color}
            role="menuitemradio"
            aria-checked={color === project.color}
            aria-label={used.includes(color) ? `${sentenceCase(color)}, used by another project` : sentenceCase(color)}
            tabIndex={-1}
            data-swatch
            className="project-swatch"
            data-color={color}
            data-hue={tileHue(color) ?? undefined}
            style={tileStyle(color)}
            data-used={used.includes(color)}
            onMouseEnter={(e) => e.currentTarget.focus()}
            onClick={() => pick(color)}
          />
        ))}
      </div>
      <label className="flex flex-col gap-1.5 px-[9px] pb-2.5 text-label text-dim">
        Custom
        <input
          ref={strip}
          type="range"
          min={0}
          max={359}
          step={1}
          value={hue}
          tabIndex={-1}
          aria-label="Custom hue"
          aria-valuetext={`${hue} degrees`}
          data-swatch
          className="project-strip w-full"
          data-hue={hue}
          style={tileStyle(String(hue))}
          onChange={(e) => {
            setHue(Number(e.target.value))
            onPreview(e.target.value)
          }}
        />
      </label>
      <button role="menuitem" tabIndex={-1} data-swatch className="composer-option text-soft" onMouseEnter={(e) => e.currentTarget.focus()} onClick={() => pick('')}>
        <Shuffle size={14} aria-hidden="true" />
        Random
      </button>
    </div>
  )
}
