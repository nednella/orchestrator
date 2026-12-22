import { useCallback, useEffect, useRef, useState } from 'react'
import { useLatestOrchestrator, useOrchestrator } from './OrchestratorContext'
import { api, on } from './api'
import type { GitHubStatus } from './types'

const GITHUB_TOAST = 'github'

// useGitHub follows the app's connection to GitHub. A missing token shows as one toast that says why and stays until there
// is a token or the owner closes it; a closed toast comes back only when a retry fails.
export function useGitHub() {
  const { pushToast, dismissToast, report } = useOrchestrator('pushToast', 'dismissToast', 'report')
  const latest = useLatestOrchestrator()
  const [status, setStatus] = useState<GitHubStatus>({ state: 'connecting', reason: '' })
  const [retrying, setRetrying] = useState(false)
  const heard = useRef(false)

  const retry = useCallback(() => {
    setRetrying(true)
    pushToast({ id: GITHUB_TOAST, tone: 'warning', sticky: true, busy: true, text: 'Connecting to GitHub…', detail: '1Password may ask you to approve it.' })
    report(() => api.connectGitHub().finally(() => setRetrying(false)))
  }, [pushToast, report])

  const show = useCallback(
    (next: GitHubStatus) => {
      setStatus(next)
      if (next.state === 'missing') {
        pushToast({ id: GITHUB_TOAST, tone: 'warning', sticky: true, busy: false, text: 'GitHub is not connected', detail: next.reason, action: { label: 'Retry', run: retry } })
      } else if (next.state === 'connected') {
        const toast = latest().toasts.find((t) => t.id === GITHUB_TOAST)
        if (toast) dismissToast(toast.key)
      }
    },
    [pushToast, dismissToast, latest, retry],
  )

  useEffect(
    () =>
      on('github', (next) => {
        heard.current = true
        show(next)
      }),
    [show],
  )
  // An event that comes before the first read is newer than what the read gives.
  useEffect(() => report(async () => {
    const first = await api.gitHubStatus()
    if (!heard.current) show(first)
  }), [report, show])

  return { missing: status.state === 'missing' || retrying, reason: status.reason, retrying, retry }
}
