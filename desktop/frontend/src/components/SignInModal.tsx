import { useEffect, useId, useRef, useState } from 'react'
import { useOrchestrator } from '../OrchestratorContext'
import { api, errorMessage } from '../api'
import { keepFocusIn } from '../focusTrap'
import { closeSignIn, useSignInOpen } from '../signInOpen'
import { useSignIn } from '../useSignIn'

// SignInModal signs the owner in to Claude, which a thread's headless Claude cannot do: it follows the sign-in the
// app runs, and takes the code a sign-in page shows when it does not finish by itself.
export function SignInModal() {
  return useSignInOpen() ? <SignIn /> : null
}

function SignIn() {
  const { focus, report } = useOrchestrator('focus', 'report')
  const { login, email, start, cancel } = useSignIn()
  const [code, setCode] = useState('')
  const [codeError, setCodeError] = useState('')
  const dialog = useRef<HTMLDivElement>(null)
  const titleId = useId()
  const state = login?.state ?? 'starting'
  const done = state === 'done'
  const retry = state === 'failed' || state === 'cancelled'

  const close = () => {
    cancel()
    closeSignIn()
  }
  const closeRef = useRef(close)
  closeRef.current = close
  const focusRef = useRef(focus)
  focusRef.current = focus

  useEffect(() => {
    const opener = document.activeElement
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        e.stopImmediatePropagation()
        closeRef.current()
      } else if (e.key === 'Tab') keepFocusIn(dialog.current, e)
    }
    window.addEventListener('keydown', onKey, true)
    return () => {
      window.removeEventListener('keydown', onKey, true)
      if (opener instanceof HTMLElement && opener.isConnected && opener !== document.body) opener.focus()
      else focusRef.current('thread')
    }
  }, [])

  const submit = () => {
    if (code.trim() === '') return
    setCodeError('')
    api.loginCode(code.trim()).then(
      () => setCode(''),
      (err) => setCodeError(errorMessage(err)),
    )
  }

  return (
    <div className="confirm-back" onMouseDown={(e) => e.target === e.currentTarget && e.preventDefault()}>
      <div ref={dialog} className="confirm-dialog" role="dialog" aria-modal="true" aria-labelledby={titleId}>
        <div className="confirm-head">
          <h2 id={titleId} className="confirm-title">
            Sign in to Claude
          </h2>
          <div className="confirm-body">
            {done && <p>{email ? `Signed in as ${email}.` : 'Signed in.'}</p>}
            {retry && <p className={state === 'failed' ? 'text-danger' : undefined}>{state === 'failed' ? login?.error || 'The sign-in failed.' : 'The sign-in was cancelled.'}</p>}
            {!done && !retry && (
              <>
                <p>Finish signing in in your browser.</p>
                {login?.url && (
                  <button className="link text-left break-all" onClick={() => report(() => api.openURL(login.url))}>
                    Open the sign-in page
                  </button>
                )}
                <label className="flex flex-col gap-1">
                  <span>If the page shows a code, paste it here</span>
                  <input
                    className="field h-9 w-full px-2.5 text-ink"
                    aria-label="Sign-in code"
                    value={code}
                    spellCheck={false}
                    autoCapitalize="off"
                    autoFocus
                    onChange={(e) => setCode(e.target.value)}
                    onKeyDown={(e) => e.key === 'Enter' && submit()}
                  />
                </label>
                {codeError && <p className="text-danger">{codeError}</p>}
              </>
            )}
          </div>
        </div>
        <div className="confirm-foot">
          {done ? (
            <button className="btn btn-primary" autoFocus onClick={closeSignIn}>
              Close
            </button>
          ) : retry ? (
            <>
              <button className="btn" onClick={closeSignIn}>
                Close
              </button>
              <button className="btn btn-primary" autoFocus onClick={start}>
                Try again
              </button>
            </>
          ) : (
            <>
              <button className="btn" onClick={close}>
                Cancel
              </button>
              <button className="btn btn-primary" disabled={code.trim() === ''} onClick={submit}>
                Submit code
              </button>
            </>
          )}
        </div>
      </div>
    </div>
  )
}
