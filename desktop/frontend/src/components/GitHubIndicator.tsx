import { Unplug } from 'lucide-react'
import { useDelayedTip } from '../useDelayedTip'
import { useGitHub } from '../useGitHub'
import { FloatingTip } from './FloatingTip'
import { titleBarButton } from './TitleBarButton'

// GitHubIndicator is in the top bar while the app has no GitHub token; a click asks for one again.
export function GitHubIndicator() {
  const { missing, reason, retrying, retry } = useGitHub()
  const { anchor, tipHandlers } = useDelayedTip()
  if (!missing) return null
  const tip = retrying ? 'Connecting to GitHub…' : `GitHub is not connected. ${reason}\nClick to retry`
  return (
    <button className={`${titleBarButton} text-idle`} aria-label="GitHub is not connected. Retry" disabled={retrying} onClick={retry} {...tipHandlers}>
      <Unplug size={14} strokeWidth={2.25} aria-hidden="true" className={retrying ? 'animate-pulse' : undefined} />
      {anchor && <FloatingTip anchor={anchor} text={tip} below />}
    </button>
  )
}
