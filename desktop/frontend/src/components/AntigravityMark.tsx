import logo from './antigravity.png'

type AntigravityMarkProps = { size?: number }

export function AntigravityMark({ size = 16 }: AntigravityMarkProps) {
  return <img src={logo} width={size} height={size} className="ui-icon flex-none" alt="" />
}
