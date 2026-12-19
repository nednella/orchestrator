import { ArrowUpDown, Columns2, Trash2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useOrchestrator } from '../OrchestratorContext'
import { api } from '../api'
import { confirmed } from '../confirm'
import { familyMedia } from '../mediaFamily'
import type { MediaGroup, ThreadMedia } from '../mediaFamily'
import { readStored, writeStored } from '../storage'
import type { Thread } from '../types'
import { ChatActionButton } from './ChatActionButton'
import { EvidenceCard } from './EvidenceCard'
import { EvidenceCompare } from './EvidenceCompare'
import { EvidenceViewer } from './EvidenceViewer'
import { Notice } from './Notice'

type EvidenceTabProps = { thread: Thread }

const ORDER_KEY = 'orchestrator.evidenceNewest'

const DELETE_ITEM = { title: 'Delete this media?', confirm: 'Delete', tone: 'danger' } as const

const deleteGroup = (group: MediaGroup) => ({
  title: `Delete ${group.items.length === 1 ? 'the item' : `all ${group.items.length} items`} ${group.own ? 'this thread showed' : `"${group.title}" showed`}?`,
  confirm: 'Delete all',
  tone: 'danger' as const,
})

// EvidenceTab is the Media view: what the thread showed and, under it, what each of its descendants showed, one
// group per thread.
export function EvidenceTab({ thread }: EvidenceTabProps) {
  const { evidence, threads, report } = useOrchestrator('evidence', 'threads', 'report')
  const [newestFirst, setNewestFirst] = useState(() => readStored(ORDER_KEY, false))
  const [comparing, setComparing] = useState(false)
  const [picked, setPicked] = useState<string[]>([])
  const [viewing, setViewing] = useState<string | null>(null)
  const [showCompare, setShowCompare] = useState(false)

  const groups = useMemo(() => familyMedia(thread, threads, evidence, newestFirst), [thread, threads, evidence, newestFirst])
  const items = useMemo(() => groups.flatMap((g) => g.items), [groups])
  const images = items.filter((i) => i.kind === 'image')
  const [left, right] = picked.map((key) => items.find((i) => keyOf(i) === key))

  const toggle = (key: string) => setPicked((list) => (list.includes(key) ? list.filter((x) => x !== key) : [...list.slice(-1), key]))
  const remove = (item: ThreadMedia) => report(() => confirmed(DELETE_ITEM, () => api.deleteEvidence(item.thread, item.id)))
  const removeGroup = (group: MediaGroup) => report(() => confirmed(deleteGroup(group), () => api.deleteAllEvidence(group.thread)))

  if (items.length === 0) {
    return (
      <div className="absolute inset-0 flex flex-col">
        <Notice
          centered
          title="Nothing to show yet"
          hint={
            <>
              Screenshots, before and after pairs and short notes from this thread and the threads it started appear here. An agent files them with its <code className="mono">show</code> tool. You can also capture the browser yourself from its toolbar.
            </>
          }
        />
      </div>
    )
  }

  return (
    <div className="absolute inset-0 flex flex-col">
      <div className="flex min-h-11 flex-none flex-wrap items-center gap-x-1 gap-y-1 border-b border-(--border-rule) px-3 py-1.5">
        <span className="text-small text-soft tabular-nums">{comparing ? 'Pick two images' : `${items.length} ${items.length === 1 ? 'item' : 'items'}`}</span>
        <span className="ml-auto" />
        {comparing && (
          <button className="btn btn-primary h-7 rounded-full" disabled={picked.length !== 2} onClick={() => setShowCompare(true)}>
            Compare {picked.length} of 2
          </button>
        )}
        <ChatActionButton
          label={comparing ? 'Stop comparing' : 'Compare two images'}
          pressed={comparing}
          disabled={images.length < 2}
          onClick={() => {
            setComparing(!comparing)
            setPicked([])
          }}
        >
          <Columns2 size={14} aria-hidden="true" />
          {comparing ? 'Done' : 'Compare'}
        </ChatActionButton>
        <ChatActionButton
          label={newestFirst ? 'Show the oldest first' : 'Show the newest first'}
          onClick={() => {
            writeStored(ORDER_KEY, !newestFirst)
            setNewestFirst(!newestFirst)
          }}
        >
          <ArrowUpDown size={14} aria-hidden="true" />
          {newestFirst ? 'Newest first' : 'Oldest first'}
        </ChatActionButton>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto">
        {groups.map((group) => (
          <section key={group.thread} aria-label={group.own ? 'This thread' : group.title} className="border-b border-(--border-rule) last:border-b-0">
            <header className="flex min-h-9 items-center gap-2 px-3 pt-2">
              <h3 className="min-w-0 truncate text-small font-medium text-ink">{group.own ? 'This thread' : group.title}</h3>
              <span className="flex-none text-small text-dim tabular-nums">{group.items.length}</span>
              <span className="ml-auto" />
              {!comparing && (
                <ChatActionButton label={`Delete everything ${group.own ? 'this thread' : group.title} showed`} muted onClick={() => removeGroup(group)}>
                  <Trash2 size={14} aria-hidden="true" />
                  Delete all
                </ChatActionButton>
              )}
            </header>
            <div className="grid auto-rows-max grid-cols-[repeat(auto-fill,minmax(13rem,1fr))] content-start gap-3 p-3">
              {group.items.map((item) => (
                <EvidenceCard
                  key={keyOf(item)}
                  item={item}
                  selectable={comparing && item.kind === 'image'}
                  selected={picked.includes(keyOf(item))}
                  onOpen={() => setViewing(item.id)}
                  onToggle={() => toggle(keyOf(item))}
                  onDelete={() => remove(item)}
                />
              ))}
            </div>
          </section>
        ))}
      </div>
      {viewing && <EvidenceViewer items={images} startId={viewing} onClose={() => setViewing(null)} />}
      {showCompare && left && right && <EvidenceCompare left={left} right={right} onClose={() => setShowCompare(false)} />}
    </div>
  )
}

// keyOf names an item across the family: two threads may each file an item of the same id.
const keyOf = (item: ThreadMedia) => `${item.thread}/${item.id}`
