import { Bot } from 'lucide-react'
import type { ReactElement } from 'react'
import { providerColor } from '../usage'
import { AntigravityMark } from './AntigravityMark'
import { ClaudeMark } from './ClaudeMark'
import { CodexMark } from './CodexMark'

type ProviderMarkProps = { provider: string; size?: number }

const MARKS: Record<string, (size: number) => ReactElement> = {
  claude: (size) => <ClaudeMark size={size} />,
  agy: (size) => <AntigravityMark size={size} />,
  codex: (size) => <CodexMark size={size} />,
}

// ProviderMark is an agent's logo, and a robot in the agent's colour for one with no logo here.
export function ProviderMark({ provider, size = 20 }: ProviderMarkProps) {
  return MARKS[provider]?.(size) ?? <Bot size={size} className="flex-none" aria-hidden="true" style={{ color: providerColor(provider) }} />
}
