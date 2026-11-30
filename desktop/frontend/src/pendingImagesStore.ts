import { useSyncExternalStore } from 'react'
import type { PreviewImage } from './images'

// The images of each composer's next message, kept while the app runs, since a composer goes when another thread or
// project is shown. A thread's composer holds them under the thread's id, a project's home composer under homeComposer.
const kept = new Map<string, PreviewImage[]>()
const listeners = new Set<() => void>()
const none: PreviewImage[] = []

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

// A project key holds no '/' and a thread's id always does, so the two never meet.
export const homeComposer = (projectKey: string) => `home:${projectKey}`

export const pendingImagesOf = (composer: string): PreviewImage[] => kept.get(composer) ?? none

export function usePendingImagesOf(composer: string | undefined): PreviewImage[] {
  return useSyncExternalStore(subscribe, () => (composer === undefined ? none : pendingImagesOf(composer)))
}

export function setPendingImages(composer: string, images: PreviewImage[]) {
  if (images.length === 0) kept.delete(composer)
  else kept.set(composer, images)
  listeners.forEach((listener) => listener())
}

// forgetPendingImages drops the images kept for a thread or a project that is gone.
export function forgetPendingImages(composer: string) {
  if (kept.has(composer)) setPendingImages(composer, none)
}
