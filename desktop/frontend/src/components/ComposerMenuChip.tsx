import { ChevronDown } from 'lucide-react'
import { useCallback, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { ComposerMenuPopup } from './ComposerMenuPopup'

type ComposerMenuChipProps = {
  label: string
  children: ReactNode
  menu(close: () => void): ReactNode
}

export function ComposerMenuChip({ label, children, menu }: ComposerMenuChipProps) {
  const [open, setOpen] = useState(false)
  const trigger = useRef<HTMLButtonElement>(null)
  const close = useCallback(() => setOpen(false), [])

  return (
    <div className="min-w-0">
      <button
        ref={trigger}
        className="composer-chip max-w-full"
        aria-label={label}
        aria-haspopup="dialog"
        aria-expanded={open}
        onMouseDown={(e) => e.preventDefault()}
        onClick={() => setOpen(!open)}
      >
        {children}
        <ChevronDown size={12} aria-hidden="true" />
      </button>
      {open && (
        <ComposerMenuPopup label={label} trigger={trigger} onClose={close}>
          {menu(close)}
        </ComposerMenuPopup>
      )}
    </div>
  )
}
