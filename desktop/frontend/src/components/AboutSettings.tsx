import { useLayout } from '../LayoutContext'
import { useOrchestrator } from '../OrchestratorContext'
import { useAppVersion } from '../useAppVersion'
import { updateAction, updateLabel, updateStatus } from '../updateButton'
import { useUpdateClick } from '../useUpdateClick'
import { SettingsPage } from './SettingsPage'
import { SettingsRow } from './SettingsRow'
import { SettingsSection } from './SettingsSection'

const ICONS = import.meta.glob<string>('../../../build/themes/icon-*.svg', { eager: true, query: '?url', import: 'default' })

export function AboutSettings() {
  const { setOverlay, update } = useOrchestrator('setOverlay', 'update')
  const { theme } = useLayout()
  const version = useAppVersion()
  const onUpdate = useUpdateClick()

  const ready = update.status === 'available' || update.status === 'downloaded' || update.status === 'installed'
  return (
    <SettingsPage>
      <SettingsSection title="orchestrator" plain>
        <div className="flex items-center gap-3.5 rounded-xl border border-(--border-rule) bg-(--bg-card) px-4 py-5">
          <img src={ICONS[`../../../build/themes/icon-${theme}.svg`]} alt="" className="size-12 flex-none" />
          <div className="min-w-0">
            <p className="font-brand text-[1.25rem] leading-tight font-bold">
              orchestrator<span className="text-[1.4em] leading-none font-black text-accent">.</span>
            </p>
            <p className="mt-0.5 text-small text-dim">{version === 'dev' ? 'Development build' : version && `Version ${version}`}</p>
          </div>
        </div>
      </SettingsSection>
      <SettingsSection title="App">
        <SettingsRow
          title="Updates"
          description={updateStatus(update)}
          control={
            <button className={`btn h-7 flex-none px-2.5 ${ready ? 'btn-primary' : ''}`} disabled={updateAction(update) === null} onClick={onUpdate}>
              {updateLabel(update)}
            </button>
          }
        />
        <SettingsRow
          title="What's new"
          description="The changes in the version you run."
          control={
            <button className="btn h-7 flex-none px-2.5" onClick={() => setOverlay('changelog')}>
              Open
            </button>
          }
        />
      </SettingsSection>
    </SettingsPage>
  )
}
