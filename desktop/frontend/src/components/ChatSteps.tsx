import { workBeats } from '../chatBeats'
import type { WorkStep } from '../chatTimeline'
import { ChatBeat } from './ChatBeat'

type ChatStepsProps = { thread: string; steps: WorkStep[]; running: boolean; folder: string }

// ChatSteps is the rail of a fold or a subagent: each thought or text it wrote, with the tool calls after it as one line.
export function ChatSteps({ thread, steps, running, folder }: ChatStepsProps) {
  return (
    <div className="chat-rail">
      {workBeats(steps).map((b) => (
        <ChatBeat key={b.key} thread={thread} beat={b} running={running} folder={folder} />
      ))}
    </div>
  )
}
