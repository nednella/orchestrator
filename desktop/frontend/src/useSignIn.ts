import { useCallback, useEffect, useRef, useState } from 'react'
import { api, errorMessage, on } from './api'
import { loginRunning } from './auth'
import type { AuthLogin } from './types'

// useSignIn runs a sign-in from the moment it mounts: the sign-in as the app last told it, and who is signed in once it
// is done. start begins another sign-in after one failed.
export function useSignIn() {
  const [login, setLogin] = useState<AuthLogin | null>(null)
  const [email, setEmail] = useState('')
  const running = useRef(false)
  const live = useRef(true)

  const start = useCallback(() => {
    setLogin({ state: 'starting', url: '', error: '' })
    api.login().catch((err) => setLogin({ state: 'failed', url: '', error: errorMessage(err) }))
  }, [])

  useEffect(() => {
    live.current = true
    const off = on('auth:login', (next) => {
      setLogin(next)
      if (next.state === 'done') api.authStatus().then((s) => live.current && setEmail(s.email), () => undefined)
    })
    if (!running.current) {
      running.current = true
      start()
    }
    return () => {
      live.current = false
      off()
    }
  }, [start])

  const cancel = useCallback(() => {
    if (loginRunning(login)) api.loginCancel().catch(() => undefined)
  }, [login])

  return { login, email, start, cancel }
}
