import { Fragment, useEffect, useRef, useState } from 'react'
import type { KeyboardEvent, MouseEvent, ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { useFloatingAt } from '../useFloatingAt'
import type { Point } from '../useFloatingAt'
import { ContextSubmenu } from './ContextSubmenu'

// SubmenuProps is what a submenu gets: focus says the keyboard opened it, so it takes the focus; onDone closes the
// whole menu, onBack only the submenu, with the focus back on its row.
export type SubmenuProps = { focus: boolean; onDone(): void; onBack(): void }

// detail is a line under the label that says what the item does to the thread now. trail shows at the row's end. An
// item with a submenu opens it beside the row on hover, a click or the right arrow, and has no run.
export type MenuItem = { label: string; run?(e: MouseEvent): void; danger?: boolean; separated?: boolean; detail?: string; trail?: ReactNode; submenu?(props: SubmenuProps): ReactNode }

type ContextMenuProps = { label: string; at: Point; items: (MenuItem | false)[]; onClose(): void }

export function ContextMenu({ label, at, items, onClose }: ContextMenuProps) {
  const menu = useRef<HTMLDivElement>(null)
  const rows = useRef(new Map<string, HTMLButtonElement>())
  const [open, setOpen] = useState<{ label: string; focus: boolean } | null>(null)
  const back = () => {
    if (open) rows.current.get(open.label)?.focus()
    setOpen(null)
  }
  const style = useFloatingAt(menu, at, onClose, open ? back : onClose)
  const shown = items.filter((item): item is MenuItem => item !== false)

  useEffect(() => {
    menu.current?.querySelector<HTMLElement>('[role="menuitem"]')?.focus()
  }, [])

  // The menu renders in a portal, so React would still pass its keys and clicks up to the row and the list.
  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    e.stopPropagation()
    const buttons = [...e.currentTarget.querySelectorAll<HTMLElement>(':scope > [role="menuitem"]')]
    const at = buttons.indexOf(document.activeElement as HTMLElement)
    const moves: Record<string, number | undefined> = { ArrowDown: at + 1, ArrowUp: at - 1, Home: 0, End: buttons.length - 1 }
    const to = moves[e.key]
    if (e.key === 'Tab') {
      e.preventDefault()
      onClose()
      return
    }
    const item = shown.find((i) => rows.current.get(i.label) === document.activeElement)
    if (e.key === 'ArrowRight' && item?.submenu) {
      e.preventDefault()
      setOpen({ label: item.label, focus: true })
      return
    }
    if (to === undefined || (at < 0 && open)) return
    e.preventDefault()
    setOpen(null)
    buttons[(to + buttons.length) % buttons.length]?.focus()
  }

  return createPortal(
    <div
      ref={menu}
      role="menu"
      aria-label={label}
      className="popup fade-in min-w-44"
      style={style}
      onKeyDown={onKeyDown}
      onContextMenu={(e) => {
        e.preventDefault()
        e.stopPropagation()
      }}
    >
      {shown.map((item) => (
        <Fragment key={item.label}>
          {item.separated && <div role="separator" className="mx-2 my-1 h-px bg-line" />}
          <button
            ref={(el) => {
              if (el) rows.current.set(item.label, el)
              else rows.current.delete(item.label)
            }}
            role="menuitem"
            tabIndex={-1}
            className={item.detail ? 'composer-option h-auto items-start py-1.5' : 'composer-option'}
            data-danger={item.danger}
            aria-haspopup={item.submenu ? 'menu' : undefined}
            aria-expanded={item.submenu ? open?.label === item.label : undefined}
            onMouseEnter={(e) => {
              e.currentTarget.focus()
              setOpen(item.submenu ? { label: item.label, focus: false } : null)
            }}
            onClick={(e) => {
              if (item.submenu) {
                setOpen({ label: item.label, focus: true })
                return
              }
              onClose()
              item.run?.(e)
            }}
          >
            {item.detail ? (
              <span className="flex min-w-0 flex-1 flex-col">
                <span>{item.label}</span>
                <span className="text-label text-soft">{item.detail}</span>
              </span>
            ) : (
              item.label
            )}
            {item.trail}
          </button>
          {item.submenu && open?.label === item.label && (
            <ContextSubmenu row={rows.current.get(item.label)}>{item.submenu({ focus: open.focus, onDone: onClose, onBack: back })}</ContextSubmenu>
          )}
        </Fragment>
      ))}
    </div>,
    document.body,
  )
}
