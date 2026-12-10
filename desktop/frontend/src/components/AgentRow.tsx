import { useOrchestrator } from '../OrchestratorContext'
import { useLayout } from '../LayoutContext'
import type { AgentItem } from '../chatTimeline'
import { AGENT_STATE_LABEL } from '../stateMeta'
import { ClaudeMark } from './ClaudeMark'
import { ContextCardRow } from './ContextCardRow'

type AgentRowProps = { thread: string; agent: AgentItem }

// AgentRow is a subagent of thread in its context card, with its state; a click opens what the subagent did.
export function AgentRow({ thread, agent }: AgentRowProps) {
  const a = useOrchestrator('openAgent')
  const { focusPanel } = useLayout()
  const end = <span className={agent.state === 'failed' ? 'text-danger' : undefined}>{AGENT_STATE_LABEL[agent.state]}</span>
  const open = () => {
    a.openAgent(thread, agent.id)
    focusPanel('centre')
  }
  return <ContextCardRow icon={<ClaudeMark size={16} />} label={agent.description} end={end} onClick={open} />
}
