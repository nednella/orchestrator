import { Asterisk, Bot } from 'lucide-react'
import type { ReactElement } from 'react'
import { providerColor, providerInk } from '../usage'
import { AntigravityMark } from './AntigravityMark'
import { ClaudeMark } from './ClaudeMark'
import { CodexMark } from './CodexMark'

type ProviderMarkProps = { provider: string; size?: number; outline?: boolean }

// Each agent's mark, and the outlined one that stands among line icons.
const MARKS: Record<string, { mark(size: number): ReactElement; outline(size: number): ReactElement }> = {
  claude: {
    mark: (size) => <ClaudeMark size={size} />,
    outline: (size) => <Asterisk size={size} aria-hidden="true" style={{ color: providerInk('claude') }} />,
  },
  agy: {
    mark: (size) => <AntigravityMark size={size} />,
    outline: (size) => <AntigravityMark size={size} outline />,
  },
  codex: {
    mark: (size) => <CodexMark size={size} />,
    outline: (size) => <CodexMark size={size} outline />,
  },
}

// ProviderMark is an agent's icon, and a robot in the agent's colour for one with no mark here.
export function ProviderMark({ provider, size = 20, outline = false }: ProviderMarkProps) {
  const marks = MARKS[provider]
  if (marks) return outline ? marks.outline(size) : marks.mark(size)
  return <Bot size={size} className="flex-none" aria-hidden="true" style={{ color: outline ? providerInk(provider) : providerColor(provider) }} />
}
