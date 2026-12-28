import { Zap } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useOrchestrator, useOrchestratorSelector } from '../OrchestratorContext'
import { ACCESS_NAME, showsAccessIcon } from '../access'
import { api } from '../api'
import { agentNamed, agentOf, effortName, modelAlias, modelName, supportsFast } from '../model'
import type { Access, ModelChoice, ThreadAgent } from '../types'
import { AccessIcon } from './AccessIcon'
import { ComposerMenuChip } from './ComposerMenuChip'
import { ModelPicker } from './ModelPicker'
import { ProviderMark } from './ProviderMark'

// model and effort are the user's picks, '' to leave them to the issue's labels, the action and the agent's settings.
// Without onModel the model is a running thread's, which the menu shows and does not change; the effort and fast mode
// are its own to change while the thread runs, with onEffort and onFast. accessOff is why the access cannot change
// now, '' when it can. grants makes access an orchestrator's grant, the most access its children get.
// agent is the one a thread runs; without it, it is the shown model's.
type ComposerModelChipProps = {
  agent?: Pick<ThreadAgent, 'provider' | 'providerLabel'>
  model: string
  effort: string
  fast: boolean
  access: Access
  accessOff: string
  grants?: boolean
  onModel?(model: string): void
  onEffort?(effort: string): void
  onFast?(fast: boolean): void
  onAccess(access: Access): void
}

export function ComposerModelChip({ agent, model, effort, fast, access, accessOff, grants = false, onModel, onEffort, onFast, onAccess }: ComposerModelChipProps) {
  const { report } = useOrchestrator('report')
  const projectKey = useOrchestratorSelector((a) => a.project?.key ?? '')
  const defaultAccess = useOrchestratorSelector((a) => a.settings.threadAccess)
  const agents = useOrchestratorSelector((a) => a.agents)
  // of is the pick the defaults were read for.
  const [settings, setSettings] = useState<ModelChoice & { of?: string }>({ model: '', effort: '' })
  const fixed = !onModel

  useEffect(() => {
    if (fixed) return
    let current = true
    report(async () => {
      const [base, picked] = await Promise.all([api.defaultModel(), model ? api.defaultModel(model) : null])
      if (current) setSettings({ model: base.model, effort: (picked ?? base).effort, of: model })
    })
    return () => {
      current = false
    }
  }, [fixed, projectKey, model, report])

  const defaults = { model: modelAlias(agentOf(agents, settings.model), settings.model), effort: settings.effort }
  const shownModel = model || defaults.model
  const shownEffort = effort || defaults.effort
  const runs = agent ? agentNamed(agents, agent.provider) : agentOf(agents, shownModel)
  const { provider = '', providerLabel = '' } = agent ?? runs ?? {}
  const modelText = modelName(runs, shownModel)
  const effortText = effortName(runs, shownEffort)
  const fastOn = fast && supportsFast(runs, shownModel)
  // The mark tells the agents apart only for the eye.
  const label = [agents.length > 1 && providerLabel, modelText, effortText, fastOn && 'fast'].filter(Boolean).join(' ') || 'Default'

  return (
    <ComposerMenuChip
      label={`Model, effort and access: ${label}, ${grants ? 'children ' : ''}${ACCESS_NAME[access]}`}
      menu={() => <ModelPicker agent={runs} agentLabel={providerLabel} model={model} effort={effort} fast={fast} defaults={defaults} defaultsRead={fixed || settings.of === model} access={access} accessOff={accessOff} grants={grants} onModel={onModel} onEffort={onEffort} onFast={onFast} onAccess={onAccess} />}
    >
      {showsAccessIcon(access, defaultAccess) && (
        <span className="flex text-soft" title={`Access: ${ACCESS_NAME[access]}`}>
          <AccessIcon access={access} />
        </span>
      )}
      <ProviderMark provider={provider} size={16} />
      {modelText || effortText ? (
        <>
          {modelText && <span className="min-w-0 truncate">{modelText}</span>}
          {effortText && <span className="composer-chip-detail flex-none">{effortText}</span>}
          {fastOn && <Zap size={13} fill="currentColor" aria-label="Fast mode on" role="img" style={{ color: 'var(--agent-claude)' }} />}
        </>
      ) : (
        <span>Default</span>
      )}
    </ComposerMenuChip>
  )
}
