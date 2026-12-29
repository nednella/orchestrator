import { useEffect, useRef, useState } from 'react'
import type { ReactNode, RefObject } from 'react'
import { createPortal } from 'react-dom'
import { keepFocusIn } from '../focusTrap'
import { useFloatingAt } from '../useFloatingAt'
import type { Point } from '../useFloatingAt'

type ComposerMenuPopupProps = {
  label: string
  trigger: RefObject<HTMLButtonElement | null>
  children: ReactNode
  onClose(): void
}

const GAP_PX = 6

function pointOver(button: HTMLElement | null): Point {
  const box = button?.getBoundingClientRect()
  return { x: box?.right ?? 0, y: (box?.top ?? 0) - GAP_PX }
}

export function ComposerMenuPopup({ label, trigger, children, onClose }: ComposerMenuPopupProps) {
  const popup = useRef<HTMLDivElement>(null)
  const [at, setAt] = useState(() => pointOver(trigger.current))
  // A popup inside the menu closes first, on its own Esc.
  const onEscape = () => {
    if (!popup.current?.querySelector('[role="dialog"]')) onClose()
  }
  const style = useFloatingAt(popup, at, onClose, onEscape, trigger)

  useEffect(() => {
    const follow = () => setAt(pointOver(trigger.current))
    const sizes = new ResizeObserver(follow)
    const panel = trigger.current?.closest('[data-panel]')
    if (popup.current) sizes.observe(popup.current)
    if (panel) sizes.observe(panel)
    // A panel that opens from a shortcut takes the focus, and may cover the button.
    const focused = (e: FocusEvent) => {
      const to = (e.target as Element).closest('[data-panel]')
      if (to && to !== panel) onClose()
    }
    window.addEventListener('scroll', follow, true)
    document.addEventListener('focusin', focused)
    return () => {
      sizes.disconnect()
      window.removeEventListener('scroll', follow, true)
      document.removeEventListener('focusin', focused)
    }
  }, [trigger, onClose])

  return createPortal(
    <div
      ref={popup}
      className="composer-menu fade-in"
      role="dialog"
      aria-label={label}
      style={style}
      onMouseDown={(e) => e.preventDefault()}
      onKeyDown={(e) => {
        if (e.key === 'Tab') keepFocusIn(popup.current, e.nativeEvent)
      }}
    >
      {children}
    </div>,
    document.body,
  )
}
