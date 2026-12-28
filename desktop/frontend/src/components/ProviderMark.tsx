import { Asterisk } from 'lucide-react'
import type { ReactElement } from 'react'
import { providerColor } from '../usage'
import { AntigravityMark } from './AntigravityMark'
import { ClaudeMark } from './ClaudeMark'

type ProviderMarkProps = { provider: string; size?: number; outline?: boolean }

// Each agent's mark, and the outlined one that stands among line icons.
const MARKS: Record<string, { mark(size: number): ReactElement; outline(size: number): ReactElement }> = {
  claude: {
    mark: (size) => <ClaudeMark size={size} />,
    outline: (size) => <Asterisk size={size} aria-hidden="true" style={{ color: 'var(--agent-claude)' }} />,
  },
  agy: {
    mark: (size) => <AntigravityMark size={size} />,
    outline: (size) => <AntigravityMark size={size} outline />,
  },
}

// ProviderMark is an agent's icon, and a dot for an agent with no mark here.
export function ProviderMark({ provider, size = 20, outline = false }: ProviderMarkProps) {
  const marks = MARKS[provider]
  if (marks) return outline ? marks.outline(size) : marks.mark(size)
  return <span className="inline-block flex-none rounded-full" style={{ width: size * 0.6, height: size * 0.6, margin: size * 0.2, backgroundColor: providerColor(provider) }} aria-hidden="true" />
}
