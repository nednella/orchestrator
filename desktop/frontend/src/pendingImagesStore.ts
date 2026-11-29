import { useSyncExternalStore } from 'react'
import type { PreviewImage } from './images'

// The images of each thread's next message, kept while the app runs, since a thread's composer goes when another
// thread is shown.
const kept = new Map<string, PreviewImage[]>()
const listeners = new Set<() => void>()
const none: PreviewImage[] = []

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

export const pendingImagesOf = (thread: string): PreviewImage[] => kept.get(thread) ?? none

export function usePendingImagesOf(thread: string | undefined): PreviewImage[] {
  return useSyncExternalStore(subscribe, () => (thread === undefined ? none : pendingImagesOf(thread)))
}

export function setPendingImages(thread: string, images: PreviewImage[]) {
  if (images.length === 0) kept.delete(thread)
  else kept.set(thread, images)
  listeners.forEach((listener) => listener())
}

// forgetPendingImages drops the images kept for a thread that is gone.
export function forgetPendingImages(thread: string) {
  if (kept.has(thread)) setPendingImages(thread, none)
}
