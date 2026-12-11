import type { DragEvent } from 'react'

// SidebarDropLabel names a part of the thread list while a thread is dragged; target marks it as where the drop goes.
type SidebarDropLabelProps = { name: string; target: boolean; onDragOver(e: DragEvent): void; onDrop(e: DragEvent): void }

export function SidebarDropLabel({ name, target, onDragOver, onDrop }: SidebarDropLabelProps) {
  return (
    <div className="flex h-8 flex-none items-center gap-2 px-3.5" onDragOver={onDragOver} onDrop={onDrop}>
      <span className={`text-small font-medium ${target ? 'text-ink' : 'text-soft'}`}>
        {name}
      </span>
      <span className={`h-px flex-1 ${target ? 'bg-accent' : 'bg-line'}`} aria-hidden="true" />
    </div>
  )
}
