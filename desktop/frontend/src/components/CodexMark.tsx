type CodexMarkProps = { size?: number; outline?: boolean }

// An open book, as a codex is one: a drawing of our own, not OpenAI's logo.
export function CodexMark({ size = 16, outline = false }: CodexMarkProps) {
  const color = outline ? 'var(--agent-codex)' : 'var(--provider-codex)'
  return (
    <svg viewBox="0 0 24 24" width={size} height={size} className="ui-icon flex-none" fill={outline ? 'none' : color} stroke={color} strokeWidth={2} strokeLinejoin="round" aria-hidden="true">
      <path d="M10.5 7.5C8.5 6 6 5.5 2.5 5.5v12c3.5 0 6 .5 8 2z" />
      <path d="M13.5 7.5c2-1.5 4.5-2 8-2v12c-3.5 0-6 .5-8 2z" />
    </svg>
  )
}
