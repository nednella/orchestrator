import { Paperclip } from 'lucide-react'
import { useRef } from 'react'
import type { PendingImages } from '../usePendingImages'

type AttachImagesProps = { pending: PendingImages }

export function AttachImages({ pending }: AttachImagesProps) {
  const picker = useRef<HTMLInputElement>(null)
  return (
    <>
      <button className="composer-chip" title="Attach images" aria-label="Attach images" onMouseDown={(e) => e.preventDefault()} onClick={() => picker.current?.click()}>
        <Paperclip size={14} aria-hidden="true" />
      </button>
      <input
        ref={picker}
        type="file"
        accept="image/png,image/jpeg,image/gif,image/webp"
        multiple
        hidden
        onChange={(e) => {
          pending.attach(e.currentTarget)
          e.currentTarget.value = ''
        }}
      />
    </>
  )
}
