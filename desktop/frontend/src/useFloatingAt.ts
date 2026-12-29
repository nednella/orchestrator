import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { CSSProperties, RefObject } from 'react'
import { floatingPlace } from './floatingPlace'

export type Point = { x: number; y: number }

// Places a fixed popup at a point and keeps it inside the window, flipping it above the point when it would run
// off the bottom. Escape, a click outside and a resize close it; focus goes back where it was if it was left nowhere.
// onEscape, when given, runs on Escape in place of onClose, as when Escape first closes a submenu. trigger, when given,
// is the button under the popup: the popup opens above the point and ends at it, and a click on the button is not outside.
export function useFloatingAt(popup: RefObject<HTMLElement | null>, at: Point, onClose: () => void, onEscape = onClose, trigger?: RefObject<HTMLElement | null>): CSSProperties {
  const [place, setPlace] = useState<Point | null>(null)
  // Read at the first render, before the popup takes the focus: React's StrictMode runs effects twice in development.
  const [before] = useState(() => document.activeElement as HTMLElement | null)
  const close = useRef(onClose)
  const escapeKey = useRef(onEscape)

  useLayoutEffect(() => {
    close.current = onClose
    escapeKey.current = onEscape
  })

  useLayoutEffect(() => {
    const el = popup.current
    if (!el) return
    const { width, height } = el.getBoundingClientRect()
    setPlace(floatingPlace(at, { width, height }, { width: window.innerWidth, height: window.innerHeight }, trigger !== undefined))
  }, [popup, at, trigger])

  useEffect(() => {
    const outside = (e: MouseEvent) => {
      const target = e.target as Node
      if (!popup.current?.contains(target) && !trigger?.current?.contains(target)) close.current()
    }
    const escape = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      e.preventDefault()
      e.stopPropagation()
      escapeKey.current()
    }
    window.addEventListener('mousedown', outside, true)
    window.addEventListener('keydown', escape, true)
    const resize = () => close.current()
    window.addEventListener('resize', resize)
    return () => {
      window.removeEventListener('mousedown', outside, true)
      window.removeEventListener('keydown', escape, true)
      window.removeEventListener('resize', resize)
      if (document.activeElement === document.body || !document.activeElement) before?.focus()
    }
  }, [popup, before, trigger])

  return place ? { left: place.x, top: place.y } : { left: at.x, top: at.y, opacity: 0 }
}
