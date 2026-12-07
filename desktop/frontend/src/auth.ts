import type { Command } from './chatTimeline'
import type { AuthLogin } from './types'

// The slash commands that sign in or out of Claude from a thread's composer, as the slash menu lists them. The app
// handles them, since a thread's Claude runs headless and refuses /login and /logout.
export function authCommands(): Command[] {
  return [
    { name: 'login', description: 'Sign in to Claude', argumentHint: '', builtin: true },
    { name: 'logout', description: 'Sign out of Claude', argumentHint: '', builtin: true },
  ]
}

// authCommand reads a message that is /login or /logout and nothing else, or null for any other message.
export function authCommand(text: string): 'login' | 'logout' | null {
  const match = /^\/(login|logout)$/i.exec(text.trim())
  return match ? (match[1].toLowerCase() as 'login' | 'logout') : null
}

// authFailed says an assistant message is Claude's answer to a turn it could not run signed out.
export const authFailed = (apiError?: string): boolean => apiError === 'authentication_failed'

// refusedCommand is the name of the command Claude refused because it runs only in its own terminal, when the
// message's whole text is that refusal, or '' for any other text.
export function refusedCommand(text: string): string {
  return /^\/([\w:.-]+) isn['’]t available in this environment\.?$/.exec(text.trim())?.[1] ?? ''
}

// loginRunning says a sign-in has started and not ended.
export const loginRunning = (login: AuthLogin | null): boolean => login?.state === 'starting' || login?.state === 'waiting'
