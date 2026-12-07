import { openSignIn } from '../signInOpen'

// ChatAuthNote follows the reply of a turn that ran signed out, with the way to sign in.
export function ChatAuthNote() {
  return (
    <div role="alert" className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 px-1 pt-3 text-small">
      <span className="min-w-0 text-danger">Claude is signed out, so this thread cannot run.</span>
      <button className="btn h-6 flex-none px-2 text-label" onClick={openSignIn}>
        Sign in
      </button>
    </div>
  )
}
