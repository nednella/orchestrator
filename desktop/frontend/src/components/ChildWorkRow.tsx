import type { Thread } from '../types'
import { childWork } from '../contextCard'
import { ChildRow } from './ChildRow'
import { ChildRowWithChanges } from './ChildRowWithChanges'

type ChildWorkRowProps = { child: Thread }

export function ChildWorkRow({ child }: ChildWorkRowProps) {
  return childWork(child).ownChanges ? <ChildRowWithChanges child={child} /> : <ChildRow child={child} changes={null} />
}
