import { useOrchestrator } from './OrchestratorContext'
import { api } from './api'
import { askConfirm } from './confirm'
import { installConfirm, updateAction } from './updateButton'

// useUpdateClick is what a click on an update control does for where the update stands: nothing while a check or a
// download runs.
export function useUpdateClick(): () => void {
  const { update, report } = useOrchestrator('update', 'report')
  const action = updateAction(update)
  return () => {
    if (action === null) return
    report(async () => {
      if (action === 'check') await api.checkUpdate()
      if (action === 'download') await api.downloadUpdate()
      if (action === 'restart') await api.installUpdate()
      if (action === 'install' && (await askConfirm(installConfirm(update.version))).ok) await api.installUpdate()
    })
  }
}
