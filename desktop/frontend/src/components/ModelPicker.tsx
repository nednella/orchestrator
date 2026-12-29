import { useEffect, useRef, useState } from 'react'
import type { KeyboardEvent } from 'react'
import { useOrchestrator, useOrchestratorSelector } from '../OrchestratorContext'
import { agentOf, effortsOf, optionsAfterModel, supportsFast } from '../model'
import { effortPick, emptyList, firstTab, listedModels } from '../modelMenu'
import type { ModelTab } from '../modelMenu'
import type { Access, Agent, ModelChoice, ThreadAgent } from '../types'
import { useFavoriteModels } from '../useFavoriteModels'
import { useModelJump } from '../useModelJump'
import { ModelChoices } from './ModelChoices'
import { ModelFooter } from './ModelFooter'
import { ModelRail } from './ModelRail'
import { ModelReasoning } from './ModelReasoning'

// model and effort are the user's picks, '' until they pick; defaults are what '' resolves to, its effort for the
// model shown. Picking the default goes back to '' so the issue's labels and the action still choose. started is whether
// they are a started thread's own, which has no defaults. Without onEffort the effort is shown and not changed, and
// without onFast there is no fast mode to pick. modelOff and accessOff are why the model and the access cannot change
// now, '' when they can. keepsAgent leaves the other agents out. grants makes access an orchestrator's grant, the most
// access its children get. agent is the one whose model shows, none when the app does not know its models,
// and runs the one that runs the thread.
type ModelPickerProps = {
  agent: Agent | undefined
  runs: ThreadAgent | undefined
  model: string
  effort: string
  fast: boolean
  defaults: ModelChoice
  // Whether defaults are those of model yet: a new pick's come a moment after it.
  defaultsRead: boolean
  started: boolean
  access: Access
  modelOff: string
  accessOff: string
  keepsAgent: boolean
  grants?: boolean
  onModel(model: string): void
  onEffort?(effort: string): void
  onFast?(fast: boolean): void
  onAccess(access: Access): void
}

export function ModelPicker({ agent, runs, model, effort, fast, defaults, defaultsRead, started, access, modelOff, accessOff, keepsAgent, grants, onModel, onEffort, onFast, onAccess }: ModelPickerProps) {
  const { refreshAgents, report } = useOrchestrator('refreshAgents', 'report')
  const all = useOrchestratorSelector((a) => a.agents)
  const agents = keepsAgent ? all.filter((a) => a.provider === agent?.provider) : all
  const shownModel = model || defaults.model
  const [favorites, toggleFavorite] = useFavoriteModels()
  const [tab, setTab] = useState<ModelTab>(() => firstTab(agents, favorites, agent))
  const [query, setQuery] = useState('')
  const [highlight, setHighlight] = useState('')
  const [toLevels, setToLevels] = useState(false)
  const root = useRef<HTMLDivElement>(null)
  const search = useRef<HTMLInputElement>(null)
  const shownEffort = effort || defaults.effort
  const list = listedModels(agents, tab, query, favorites)
  const listed = (id: string) => list.some((m) => m.id === id)
  const highlighted = listed(highlight) ? highlight : listed(shownModel) ? shownModel : (list[0]?.id ?? '')

  useEffect(() => report(refreshAgents), [report, refreshAgents])

  const pickModel = (id: string) => {
    onModel(id === defaults.model ? '' : id)
    // A model without fast mode or ultracode turns them off, which the app does itself for a started thread.
    if (started) return
    const next = optionsAfterModel(agentOf(agents, id), id, fast, shownEffort)
    if (next.fast !== fast) onFast?.(next.fast)
    if (next.effort !== shownEffort) onEffort?.(next.effort)
  }
  useModelJump((number) => {
    const id = list[number - 1]?.id
    if (id && !modelOff) pickModel(id)
  })

  const focus = (selector: string) => root.current?.querySelector<HTMLElement>(selector)?.focus()
  // The checked level is the picked model's only once its defaults are read.
  useEffect(() => {
    if (!toLevels || !defaultsRead) return
    setToLevels(false)
    focus('[data-effort-level][aria-checked="true"]:not(:disabled)')
  }, [toLevels, defaultsRead])
  const onSearchKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return
    const atEnd = e.currentTarget.selectionStart === query.length
    if (e.key === 'ArrowLeft' && query === '') {
      e.preventDefault()
      focus('[data-model-rail] [aria-pressed="true"]')
    } else if (e.key === 'ArrowRight' && atEnd) {
      e.preventDefault()
      if (!started && highlighted && highlighted !== shownModel) pickModel(highlighted)
      setToLevels(true)
    }
  }

  return (
    <div ref={root} className="-m-1 flex max-h-[calc(100vh-2rem)] w-[min(34rem,calc(100vw-2rem))] flex-col overflow-hidden rounded-[0.75rem]">
      <div className="flex h-72 min-h-0 max-sm:h-112">
        <ModelRail agents={agents} tab={tab} onTab={setTab} onSearch={() => search.current?.focus()} />
        <div className="flex min-h-0 min-w-0 flex-1 max-sm:flex-col">
          <ModelChoices
            tab={tab}
            query={query}
            list={list}
            empty={emptyList(agents, tab, query)}
            highlighted={highlighted}
            selected={shownModel}
            favorites={favorites}
            namesAgent={agents.length > 1}
            off={modelOff}
            searchRef={search}
            onQuery={setQuery}
            onHighlight={setHighlight}
            onPick={pickModel}
            onStar={toggleFavorite}
            onKey={onSearchKey}
          />
          <ModelReasoning
            agent={agent}
            model={shownModel}
            effort={shownEffort}
            defaultEffort={defaults.effort}
            offersDefault={defaults.effort === '' && (!started || effort === '')}
            disabled={!onEffort}
            onPick={(id) => {
              if (id !== shownEffort) onEffort?.(effortPick(id, defaults.effort))
            }}
            onBack={() => search.current?.focus()}
          />
        </div>
      </div>
      <ModelFooter
        agent={runs}
        effort={shownEffort}
        fast={fast}
        defaultEffort={defaults.effort}
        access={access}
        accessOff={accessOff}
        grants={grants}
        hasFast={supportsFast(agent, shownModel)}
        hasUltracode={effortsOf(agent, shownModel).some((e) => e.id === 'ultracode')}
        onEffort={onEffort}
        onFast={onFast}
        onAccess={onAccess}
      />
    </div>
  )
}
