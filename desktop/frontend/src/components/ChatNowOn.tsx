import { useOrchestratorSelector } from '../OrchestratorContext'
import { agentNamed, modelName } from '../model'
import { ChatNotice } from './ChatNotice'

type ChatNowOnProps = { provider: string; providerLabel: string; model: string }

export function ChatNowOn({ provider, providerLabel, model }: ChatNowOnProps) {
  const name = useOrchestratorSelector((a) => modelName(agentNamed(a.agents, provider), model))
  return <ChatNotice text={`Now on ${providerLabel} · ${name}`} error={false} />
}
