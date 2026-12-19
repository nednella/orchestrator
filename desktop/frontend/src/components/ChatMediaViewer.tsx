import { useMemo } from 'react'
import { useOrchestratorSelector } from '../OrchestratorContext'
import { EvidenceViewer } from './EvidenceViewer'

type ChatMediaViewerProps = { thread: string; startId: string; onClose(): void }

// ChatMediaViewer is the viewer of the images the thread showed, oldest first, opened on one.
export function ChatMediaViewer({ thread, startId, onClose }: ChatMediaViewerProps) {
  const all = useOrchestratorSelector((s) => s.evidence[thread])
  const images = useMemo(
    () =>
      (all ?? [])
        .filter((i) => i.kind === 'image')
        .sort((a, b) => a.at - b.at)
        .map((i) => ({ ...i, thread })),
    [all, thread],
  )
  return <EvidenceViewer items={images} startId={startId} onClose={onClose} />
}
