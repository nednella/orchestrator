import { useOrchestrator, useOrchestratorSelector } from '../OrchestratorContext'
import { ACCESSES, ACCESS_NAME, accessHint, newThreadAccess } from '../access'
import { PLACE_LABEL, placeFor } from '../place'
import { SETTING_DEFAULTS } from '../settingsDefaults'
import type { Access, Place } from '../types'
import { AccessIcon } from './AccessIcon'
import { SelectMenu } from './SelectMenu'
import type { SelectOption } from './SelectMenu'
import { SettingsPage } from './SettingsPage'
import { SettingsRow } from './SettingsRow'
import { SettingsSection } from './SettingsSection'
import { TextField } from './TextField'

const PLACES: SelectOption<Place>[] = [
  { value: 'worktree', label: PLACE_LABEL.worktree },
  { value: 'project', label: PLACE_LABEL.project },
]

export function ThreadsSettings() {
  const { settings, setProjectsDir, setThreadPlace, setThreadAccess, report } = useOrchestrator('settings', 'setProjectsDir', 'setThreadPlace', 'setThreadAccess', 'report')
  const agentLabel = useOrchestratorSelector((a) => a.agents[0]?.providerLabel ?? '')
  const place = placeFor(settings.threadPlace, false)
  const access = newThreadAccess(settings.threadAccess)
  const accessOptions: SelectOption<Access>[] = ACCESSES.map((value) => ({ value, label: ACCESS_NAME[value], icon: <AccessIcon access={value} />, description: `${accessHint(value, agentLabel)}.` }))
  return (
    <SettingsPage>
      <SettingsSection title="New projects">
        <SettingsRow
          title="Add project starts in"
          description='Where Add project makes a new project and its folder browser starts. Leave empty to use "~/code".'
          control={<TextField label="Add project base directory" value={settings.projectsDir} placeholder="~/code" onCommit={(dir) => report(() => setProjectsDir(dir))} />}
          onReset={settings.projectsDir !== SETTING_DEFAULTS.projectsDir ? () => report(() => setProjectsDir(SETTING_DEFAULTS.projectsDir)) : undefined}
        />
      </SettingsSection>
      <SettingsSection title="New threads">
        <SettingsRow
          title="Workspace"
          description="Where new threads start."
          control={<SelectMenu label="Default workspace" options={PLACES} value={place} onChange={(value) => report(() => setThreadPlace(value))} />}
          onReset={place !== SETTING_DEFAULTS.threadPlace ? () => report(() => setThreadPlace(SETTING_DEFAULTS.threadPlace)) : undefined}
        />
        <SettingsRow
          title="Permissions"
          description="Default permissions for new threads. A thread can change them in the model menu."
          control={<SelectMenu label="Default permissions" options={accessOptions} value={access} onChange={(value) => report(() => setThreadAccess(value))} />}
          onReset={access !== SETTING_DEFAULTS.threadAccess ? () => report(() => setThreadAccess(SETTING_DEFAULTS.threadAccess)) : undefined}
        />
      </SettingsSection>
    </SettingsPage>
  )
}
