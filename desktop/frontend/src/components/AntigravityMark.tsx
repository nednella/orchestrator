type AntigravityMarkProps = { size?: number; outline?: boolean }

// A planet and its ring: a neutral drawing, not Google's logo.
export function AntigravityMark({ size = 16, outline = false }: AntigravityMarkProps) {
  return (
    <svg viewBox="0 0 24 24" width={size} height={size} className="ui-icon flex-none" fill="none" stroke="var(--provider-other)" strokeWidth={2} strokeLinecap="round" aria-hidden="true">
      <circle cx="12" cy="12" r="4.5" fill={outline ? 'none' : 'var(--provider-other)'} />
      <ellipse cx="12" cy="12" rx="10.5" ry="4" transform="rotate(-35 12 12)" />
    </svg>
  )
}
