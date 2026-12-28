import { Fragment, useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { useOrchestrator, useOrchestratorSelector } from '../OrchestratorContext'
import { agentNamed, effortName, modelName } from '../model'
import { threadCardLines } from '../threadCard'
import type { CardLine, CardStat } from '../threadCard'
import type { Thread } from '../types'
import { ThreadCardLine } from './ThreadCardLine'

// anchor is the row's box: the card sits beside the sidebar, or below or above the row when the window is too narrow.
type ThreadCardProps = { id: string; thread: Thread; anchor: DOMRect }

const GAP = 12
const MARGIN = 8

const clamp = (value: number, min: number, max: number) => Math.max(min, Math.min(value, max))

export function ThreadCard({ id, thread, anchor }: ThreadCardProps) {
  const { machine, issues, memory } = useOrchestrator('machine', 'issues', 'memory')
  const card = useRef<HTMLDivElement>(null)
  const [place, setPlace] = useState<{ left: number; top: number } | null>(null)
  const lines = threadCardLines(thread, machine, issues.find((i) => i.number === thread.issue)?.title ?? '', memory?.machine ?? 0)

  useLayoutEffect(() => {
    const el = card.current
    if (!el) return
    const { width, height } = el.getBoundingClientRect()
    const beside = anchor.right + GAP
    if (beside + width <= window.innerWidth - MARGIN) {
      setPlace({ left: beside, top: clamp(anchor.top, MARGIN, window.innerHeight - height - MARGIN) })
      return
    }
    const below = anchor.bottom + 4
    const top = below + height <= window.innerHeight - MARGIN ? below : anchor.top - 4 - height
    setPlace({ left: clamp(anchor.left, MARGIN, window.innerWidth - width - MARGIN), top })
  }, [anchor])

  return createPortal(
    <div
      ref={card}
      id={id}
      role="tooltip"
      className="popup pointer-events-none flex w-[17.5rem] max-w-[calc(100vw-1rem)] flex-col gap-2 px-3 py-2.5"
      style={place ?? { left: anchor.right, top: anchor.top, opacity: 0 }}
    >
      <p className="text-body font-semibold break-words text-ink">{thread.title}</p>
      <div className="flex flex-col gap-1.5 text-small text-soft">
        {lines.map((line) => (
          <ThreadCardLine key={line.key} icon={line.icon} provider={line.provider} iconColor={line.color}>
            <LineContent line={line} provider={thread.provider} />
          </ThreadCardLine>
        ))}
      </div>
    </div>,
    document.body,
  )
}

type LineContentProps = { line: CardLine; provider: string }

function LineContent({ line, provider }: LineContentProps) {
  if (line.key === 'model') return <ModelText provider={provider} model={line.text} effort={line.detail ?? ''} />
  if (line.stats) return <MachineText name={line.text} stats={line.stats} />
  return <LineText text={line.text} detail={line.detail} />
}

type MachineTextProps = { name: string; stats: CardStat[] }

function MachineText({ name, stats }: MachineTextProps) {
  return (
    <span className="flex flex-col gap-1">
      {name && <span>{name}</span>}
      <span className="grid grid-cols-[4rem_1fr] gap-y-0.5 tabular-nums">
        {stats.map((stat) => (
          <Fragment key={stat.label}>
            <span className="text-dim">{stat.label}</span>
            <span className={stat.label === 'Cost' ? 'text-ink' : undefined}>
              {stat.value}
              {stat.detail && <span className="text-dim"> {stat.detail}</span>}
            </span>
          </Fragment>
        ))}
      </span>
    </span>
  )
}

type ModelTextProps = { provider: string; model: string; effort: string }

function ModelText({ provider, model, effort }: ModelTextProps) {
  const agent = useOrchestratorSelector((a) => agentNamed(a.agents, provider))
  const name = modelName(agent, model)
  const level = effortName(agent, effort)
  return (
    <span className="flex gap-1.5">
      {name && <span className="text-ink">{name}</span>}
      {level && <span>{level}</span>}
    </span>
  )
}

type LineTextProps = { text: string; detail?: string }

function LineText({ text, detail }: LineTextProps) {
  return (
    <>
      {text}
      {detail && <span className="text-dim"> {'· ' + detail}</span>}
    </>
  )
}
