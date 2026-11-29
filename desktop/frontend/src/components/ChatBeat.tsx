import type { Beat } from '../chatBeats'
import { ChatCallsLine } from './ChatCallsLine'
import { ChatMarkdown } from './ChatMarkdown'
import { ChatThoughtRow } from './ChatThoughtRow'

type ChatBeatProps = { thread: string; beat: Beat; running: boolean; folder: string }

// ChatBeat is one stop on a turn's rail: a dot, the thought or note, and the line of the calls that came after it.
export function ChatBeat({ thread, beat, running, folder }: ChatBeatProps) {
  const { lead, calls } = beat
  const note = lead?.kind === 'note'
  const live = lead?.kind === 'thought' && lead.live
  return (
    <div className={lead ? 'chat-beat' : 'chat-beat is-bare'}>
      <span className={`chat-beat-mark ${note ? 'text-body' : 'text-small'}`}>
        {lead && <span className={`chat-beat-dot${note ? ' is-note' : ''}${live ? ' is-live' : ''}`} />}
      </span>
      <div className="min-w-0">
        {lead?.kind === 'note' && (
          <div className="text-ink">
            <ChatMarkdown text={lead.text} thread={thread} />
          </div>
        )}
        {lead?.kind === 'thought' && <ChatThoughtRow thread={thread} id={lead.key} text={lead.text} live={lead.live} />}
        {calls.length > 0 && <ChatCallsLine thread={thread} calls={calls} running={running} folder={folder} />}
      </div>
    </div>
  )
}
