import { useLayoutEffect, useRef, useState } from 'react'
import type { CSSProperties, ReactNode } from 'react'

const EDGE_PX = 4
const GAP_PX = 4
// The popup's padding, so the submenu's first row lines up with its row.
const PAD_PX = 4

type ContextSubmenuProps = { row: HTMLElement | undefined; children: ReactNode }

// ContextSubmenu places a submenu beside its row in the menu, top-aligned with it, on the left when the right has no
// room, and kept inside the window.
export function ContextSubmenu({ row, children }: ContextSubmenuProps) {
  const panel = useRef<HTMLDivElement>(null)
  const [place, setPlace] = useState<CSSProperties | null>(null)

  useLayoutEffect(() => {
    const el = panel.current
    const menu = el?.offsetParent
    if (!el || !row || !menu) return
    const box = menu.getBoundingClientRect()
    const { width, height } = el.getBoundingClientRect()
    const right = box.right + GAP_PX + width <= window.innerWidth - EDGE_PX
    const top = Math.max(EDGE_PX, Math.min(row.getBoundingClientRect().top - PAD_PX, window.innerHeight - height - EDGE_PX)) - box.top
    setPlace(right ? { top, left: `calc(100% + ${GAP_PX}px)` } : { top, right: `calc(100% + ${GAP_PX}px)` })
  }, [row])

  return (
    <div ref={panel} className="popup fade-in" style={{ position: 'absolute', ...(place ?? { left: '100%', top: 0, opacity: 0 }) }}>
      {children}
    </div>
  )
}
