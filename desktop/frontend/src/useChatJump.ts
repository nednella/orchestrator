import { useEffect, useRef } from 'react'
import { useLatestOrchestrator, useOrchestrator } from './OrchestratorContext'
import type { ChatJump } from './chatJump'
import { closeCardPopover } from './contextCardOpen'
import { viewedAgent } from './navHistory'

// The jump asked for, kept until the thread's chat takes it, so a jump asked as the chat mounts, as when a subagent's
// view gives way to it, holds until the chat is there.
let asked: ChatJump | null = null
const listeners = new Set<() => void>()

function askChatJump(jump: ChatJump) {
  asked = jump
  listeners.forEach((listener) => listener())
}

// useChatJump calls take with each jump asked of the chat of thread while it is mounted, and with one asked just before.
// It takes a jump a frame later, once a chat that mounts has put its view where it opens, which it does again when
// React runs its effects twice.
export function useChatJump(thread: string, take: (jump: ChatJump) => void) {
  const latest = useRef(take)
  latest.current = take
  useEffect(() => {
    let frame = 0
    const check = () => {
      cancelAnimationFrame(frame)
      frame = requestAnimationFrame(() => {
        if (asked?.thread !== thread) return
        const jump = asked
        asked = null
        latest.current(jump)
      })
    }
    check()
    listeners.add(check)
    return () => {
      cancelAnimationFrame(frame)
      listeners.delete(check)
    }
  }, [thread])
}

// useShowInChat shows a row of a child in its parent's chat, from the parent's context card: the card's popover
// closes, and a subagent's view of the parent gives way to its chat.
export function useShowInChat(): (jump: ChatJump) => void {
  const { select } = useOrchestrator('select')
  const latest = useLatestOrchestrator()
  return (jump) => {
    closeCardPopover()
    if (viewedAgent(latest().viewHistory, jump.thread) !== null) select(jump.thread)
    askChatJump(jump)
  }
}
