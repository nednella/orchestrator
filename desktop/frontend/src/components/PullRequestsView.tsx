import { ExternalLink } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { api, on } from '../api'
import { PR_ICON } from '../prState'
import { useOrchestrator, useOrchestratorSelector } from '../OrchestratorContext'
import { usePullListBar } from '../usePullListBar'
import { pullsShown } from '../pullRows'
import type { PullsRead } from '../pullRows'
import type { RepoPull } from '../types'
import { ListBar } from './ListBar'
import { CenteredSpinner } from './CenteredSpinner'
import { Notice } from './Notice'

type PullRowProps = { pull: RepoPull; threadTitle: string | undefined; onOpen(): void }

function PullRow({ pull, threadTitle, onOpen }: PullRowProps) {
  const PrIcon = PR_ICON[pull.draft ? 'draft' : 'open']
  const meta = [pull.draft ? 'draft' : '', pull.branch, threadTitle ?? 'no thread'].filter(Boolean).join(' · ')
  return (
    <button className="group flex w-full min-w-0 items-start gap-2 px-4 py-2 text-left hover:bg-hover" onClick={onOpen}>
      <span className="mt-0.5 flex-none" style={{ color: `var(--pr-${pull.draft ? 'draft' : 'open'})` }}>
        <PrIcon size={14} aria-hidden="true" />
      </span>
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="truncate text-body">
          <span className="tabular-nums text-soft">#{pull.number}</span> {pull.title}
        </span>
        <span className="truncate text-label text-dim">{meta}</span>
      </span>
      <ExternalLink size={12} className="mt-1 flex-none text-dim opacity-0 group-hover:opacity-100" aria-hidden="true" />
    </button>
  )
}

// The last list read of each project, so the view shows it at once when it opens again.
const known = new Map<string, RepoPull[]>()

// PullRequestsView lists the repository's open pull requests; a row opens its pull request on GitHub.
export function PullRequestsView() {
  const { projectThreads, report, openPR } = useOrchestrator('projectThreads', 'report', 'openPR')
  const project = useOrchestratorSelector((a) => a.project?.name)
  const repo = useOrchestratorSelector((a) => a.project?.repo ?? '')
  const key = project ?? ''
  const [found, setFound] = useState<PullsRead | null>(null)
  const [failed, setFailed] = useState<string | null>(null)
  const [reading, setReading] = useState(false)
  const current = useRef(key)
  current.current = key

  const read = useCallback(() => {
    setReading(true)
    api.pullRequests().then(
      (got) => {
        if (current.current !== key) return
        known.set(key, got.pulls)
        setFound({ project: key, pulls: got.pulls, error: got.error })
        setFailed(null)
      },
      () => current.current === key && setFailed('Could not read the pull requests.'),
    ).finally(() => {
      if (current.current === key) setReading(false)
    })
  }, [key])
  useEffect(() => {
    setFailed(null)
    if (project !== undefined && repo) read()
  }, [project, repo, read])
  useEffect(() => on('github', ({ state }) => state === 'connected' && repo && read()), [repo, read])
  const shown = pullsShown(found, key, known)
  const pulls = shown.pulls
  const error = failed ?? shown.error
  const list = usePullListBar({ pulls: pulls ?? [], loading: reading, onRefresh: read })

  if (project !== undefined && !repo) return <Notice title="No repo linked" hint={`${project} has no GitHub repo, so it has no pull requests.`} centered />

  const titleOf = (p: RepoPull) => projectThreads.find((s) => s.id === p.thread)?.title
  const openPull = (p: RepoPull) => {
    const pullThread = projectThreads.find((s) => s.id === p.thread)
    report(() => (pullThread?.pr ? openPR(pullThread) : api.openURL(p.url)))
  }

  return (
    <div className="flex h-full min-h-0 flex-col">
      <ListBar {...list.bar} />
      <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
        <section aria-label="Open" className="flex min-h-0 flex-col pb-2">
          {error && (
            <p role="alert" className="px-4 pt-2 pb-1 text-small text-danger">
              {error}
            </p>
          )}
          {pulls === null ? (
            error ? null : <CenteredSpinner />
          ) : list.shown.length === 0 ? (
            list.filtering && pulls.length > 0 ? (
              <Notice title="No pull requests match" hint="Clear the search or the filters to see all of them." />
            ) : (
              <Notice title="No open pull requests" hint={`${repo || 'This project'} has none right now.`} />
            )
          ) : (
            list.shown.map((p) => <PullRow key={p.number} pull={p} threadTitle={titleOf(p)} onOpen={() => openPull(p)} />)
          )}
        </section>
      </div>
    </div>
  )
}
