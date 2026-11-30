import { useState } from 'react'
import { useOrchestrator } from './OrchestratorContext'
import { imageFiles, readImage } from './images'
import type { PreviewImage } from './images'
import { pendingImagesOf, setPendingImages, usePendingImagesOf } from './pendingImagesStore'

export type PendingImages = {
  images: PreviewImage[]
  attach(data: { files: FileList | null } | null): boolean
  remove(preview: string): void
  clear(): void
  // restore puts back images taken for a send that failed, before any attached since.
  restore(images: PreviewImage[]): void
}

// The images pasted, dropped or picked for a note or a message, held until it is sent. A composer named in the store
// (a thread's id, or homeComposer) has them held there, so they outlive it.
export function usePendingImages(composer?: string): PendingImages {
  const { report } = useOrchestrator('report')
  const [own, setOwn] = useState<PreviewImage[]>([])
  const held = usePendingImagesOf(composer)
  const update = (change: (list: PreviewImage[]) => PreviewImage[]) => (composer === undefined ? setOwn(change) : setPendingImages(composer, change(pendingImagesOf(composer))))
  return {
    images: composer === undefined ? own : held,
    attach(data) {
      const files = imageFiles(data)
      if (files.length === 0) return false
      report(async () => {
        const read = await Promise.all(files.map(readImage))
        update((list) => [...list, ...read])
      })
      return true
    },
    remove: (preview) => update((list) => list.filter((i) => i.preview !== preview)),
    clear: () => update(() => []),
    restore: (taken) => update((list) => [...taken, ...list]),
  }
}
