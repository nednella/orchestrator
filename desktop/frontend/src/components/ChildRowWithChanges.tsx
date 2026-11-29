import type { Thread } from '../types'
import { useThreadChanges } from '../useThreadChanges'
import { ChildRow } from './ChildRow'

type ChildRowWithChangesProps = { child: Thread }

export function ChildRowWithChanges({ child }: ChildRowWithChangesProps) {
  const changes = useThreadChanges(child.id, child.state)
  return <ChildRow child={child} changes={changes} />
}
