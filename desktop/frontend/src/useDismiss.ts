import { useEffect, useLayoutEffect, useRef } from 'react'
import type { RefObject } from 'react'

// A right-click menu renders in a portal, outside root: it was opened from inside root, and takes its own clicks and Esc.
const inMenu = (el: EventTarget | null) => el instanceof Element && el.closest('[role="menu"]') !== null

// useDismiss calls close at a click outside root, which holds a button and what it opened, or at Esc, which it takes
// before the page hears it. It listens from the open on, so a listener added after it hears Esc after it.
export function useDismiss(root: RefObject<HTMLElement | null>, open: boolean, close: () => void) {
  const latest = useRef(close)
  useLayoutEffect(() => {
    latest.current = close
  })
  useEffect(() => {
    if (!open) return
    const outside = (e: MouseEvent) => {
      if (!root.current?.contains(e.target as Node) && !inMenu(e.target)) latest.current()
    }
    const escape = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      if (!root.current?.contains(document.activeElement) && inMenu(document.activeElement)) return
      e.preventDefault()
      e.stopPropagation()
      latest.current()
    }
    window.addEventListener('mousedown', outside)
    window.addEventListener('keydown', escape, true)
    return () => {
      window.removeEventListener('mousedown', outside)
      window.removeEventListener('keydown', escape, true)
    }
  }, [root, open])
}
