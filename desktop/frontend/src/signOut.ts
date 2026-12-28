import { api } from './api'
import { askConfirm } from './confirm'

// signOut asks first, then signs out of Claude, and says whether it did.
export async function signOut(): Promise<boolean> {
  const { ok } = await askConfirm({ title: 'Sign out of Claude?', body: ['Every Claude thread stops working until you sign in again.'], confirm: 'Sign out', tone: 'danger' })
  if (ok) await api.logout()
  return ok
}
