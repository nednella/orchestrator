import { TriangleAlert } from 'lucide-react'

// detail is the cause of a failure, '' when there is none.
export type UsageNotice = { text: string; detail: string }

type UsageNoticesProps = { notices: UsageNotice[] }

export function UsageNotices({ notices }: UsageNoticesProps) {
  return (
    <div role="status" className="flex items-start gap-2 rounded-xl border border-[var(--border-warning)] bg-[var(--bg-warning)] px-3.5 py-3 text-body text-ink">
      <TriangleAlert size={16} aria-hidden="true" className="mt-0.5 flex-none text-[var(--text-warning)]" />
      <div className="flex min-w-0 flex-col gap-1">
        {notices.map((notice) => (
          <p key={notice.text} className="break-words" title={notice.detail || undefined}>
            {notice.text}
          </p>
        ))}
      </div>
    </div>
  )
}
