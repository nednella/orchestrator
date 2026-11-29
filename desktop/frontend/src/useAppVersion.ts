import { useEffect, useState } from 'react'
import { api } from './api'

let known = ''

// useAppVersion is the version the app runs, 'dev' for a development build, and '' until the first read answers. It
// never changes while the app runs, so it is read once.
export function useAppVersion(): string {
  const [version, setVersion] = useState(known)
  useEffect(() => {
    if (known) return
    void api.appVersion().then((v) => {
      known = v
      setVersion(v)
    })
  }, [])
  return version
}
