import { LoaderCircle } from 'lucide-react'
import { useState } from 'react'
import { isOpened, setOpened } from '../chatOpen'
import type { ToolCall } from '../chatTimeline'
import { callsLabel, callsState, toolSummary } from '../chatTools'
import { ChatToolRow } from './ChatToolRow'
import { ToolIcon } from './ToolIcon'

type ChatCallsLineProps = { thread: string; calls: ToolCall[]; running: boolean; folder: string }

// ChatCallsLine is a run of tool calls as one line, which opens to a row per call.
export function ChatCallsLine({ thread, calls, running, folder }: ChatCallsLineProps) {
  const key = `calls:${calls[0].id}`
  const [open, setOpen] = useState(() => isOpened(thread, key))
  const state = callsState(calls, running)
  const { icon } = toolSummary(calls[0].tool, calls[0].input, folder)

  return (
    <div>
      <button
        className={`flex w-full min-w-0 items-center gap-1.5 py-0.5 text-left text-small ${state.failed ? 'text-danger' : 'text-dim hover:text-ink'}`}
        aria-expanded={open}
        onClick={() => {
          setOpened(thread, key, !open)
          setOpen(!open)
        }}
      >
        {state.running ? (
          <span className="flex flex-none animate-spin" role="img" aria-label="Running">
            <LoaderCircle size={12} aria-hidden="true" />
          </span>
        ) : (
          <span className="flex flex-none">
            <ToolIcon name={icon} size={12} />
          </span>
        )}
        <span className="min-w-0 truncate">{callsLabel(calls, folder)}</span>
      </button>
      {open &&
        calls.map((c) => (
          <ChatToolRow key={c.id} thread={thread} id={c.id} tool={c.tool} input={c.input} result={c.result} error={c.error} denied={c.answer === 'deny'} running={running} folder={folder} />
        ))}
    </div>
  )
}
