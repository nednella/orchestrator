import { memo } from 'react'
import { useOrchestrator } from '../OrchestratorContext'
import { toolSummary } from '../chatTools'
import { useAnswering } from '../useAnswering'
import { ChatAllowDeny } from './ChatAllowDeny'
import { ChatNotice } from './ChatNotice'
import { ChatToolInput } from './ChatToolInput'
import { ToolIcon } from './ToolIcon'

type ChatApprovalCardProps = { thread: string; agentLabel: string; request: string; tool: string; input: unknown; notes: string[]; reason: string; expired: boolean; folder: string }

export const ChatApprovalCard = memo(function ChatApprovalCard({ thread, agentLabel, request, tool, input, notes, reason, expired, folder }: ChatApprovalCardProps) {
  if (expired) return <ChatNotice text={`The approval to use ${tool} expired`} error={false} />
  return <WaitingApproval thread={thread} agentLabel={agentLabel} request={request} tool={tool} input={input} notes={notes} reason={reason} folder={folder} />
})

type WaitingApprovalProps = { thread: string; agentLabel: string; request: string; tool: string; input: unknown; notes: string[]; reason: string; folder: string }

function WaitingApproval({ thread, agentLabel, request, tool, input, notes, reason, folder }: WaitingApprovalProps) {
  const { answer } = useOrchestrator('answer')
  const { busy, send } = useAnswering()
  const { icon, title, detail } = toolSummary(tool, input, folder)

  return (
    <div className="chat-card" data-waiting="true">
      <div className="flex min-w-0 items-center gap-2 text-small">
        <span className="flex flex-none text-dim">
          <ToolIcon name={icon} size={12} />
        </span>
        <span className="flex-none font-medium text-ink">{title}</span>
        {detail && <span className="mono min-w-0 truncate text-dim">{detail}</span>}
      </div>
      <div className="max-h-80 overflow-y-auto select-text">
        <ChatToolInput tool={tool} input={input} />
      </div>
      {notes.length > 0 && (
        <ul className="max-h-32 list-disc space-y-0.5 overflow-y-auto pl-4 text-small break-words text-soft select-text">
          {notes.map((note) => (
            <li key={note}>{note}</li>
          ))}
        </ul>
      )}
      {reason && (
        <blockquote className="border-l-2 border-line pl-2 text-small break-words text-dim select-text">
          <span className="font-medium">{agentLabel} says:</span> {reason}
        </blockquote>
      )}
      <ChatAllowDeny
        allow="Allow"
        deny="Deny"
        reasonHint={`Tell ${agentLabel} why (optional)`}
        busy={busy}
        onAllow={() => send(() => answer(thread, request, true))}
        onDeny={(reason) => send(() => answer(thread, request, false, reason))}
      />
    </div>
  )
}
