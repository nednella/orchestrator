import { CornerDownRight, X, Zap } from 'lucide-react'
import { useCallback, useEffect, useImperativeHandle, useRef, useState } from 'react'
import type { Ref, RefObject } from 'react'
import { useOrchestrator, useOrchestratorSelector } from '../OrchestratorContext'
import type { ThreadDraft } from '../OrchestratorContext'
import { ORCHESTRATOR_ACCESS, changeDisabled } from '../access'
import { api } from '../api'
import { authCommand, authCommands } from '../auth'
import { composerAction, replyLabel, replyPrefix, sendText, unseenDrafts } from '../chatComposer'
import type { ComposerAction, EscapeAction } from '../chatComposer'
import type { Timeline } from '../chatTimeline'
import { EMPTY_DRAFT, appendText, draftOf, fromMarkdown } from '../composerMarkdown'
import { pickCursor, pickListKey } from '../composerPick'
import { askConfirm } from '../confirm'
import { fastCommand, fastCommands, fastModeNote } from '../fastMode'
import { agentNamed, agentOf, modelAlias, modelName, supportsFast } from '../model'
import { changeAgentRequest } from '../modelChange'
import { openSignIn } from '../signInOpen'
import { signOut } from '../signOut'
import { sideChatCommands, sideChatQuestion, sideChatReason } from '../sideChat'
import { attachedTo, detach, setAttached, useAttached } from '../sideChatStore'
import { questionDescendant } from '../threads'
import type { ChatEvent, Thread } from '../types'
import { useFocusRequest } from '../useFocusRequest'
import { usePendingImages } from '../usePendingImages'
import { usePromptHistory } from '../usePromptHistory'
import { usePromptPicks } from '../usePromptPicks'
import { useSideChat } from '../useSideChat'
import { AttachImages } from './AttachImages'
import { ChatQueued } from './ChatQueued'
import { Composer } from './Composer'
import type { ComposerInput } from './ComposerEditor'
import { ComposerModelChip } from './ComposerModelChip'
import { ComposerPickList } from './ComposerPickList'
import { NoteImages } from './NoteImages'
import { SideChatChip } from './SideChatChip'

// A send that gets no answer in this long lets the composer send again.
const sendWait = 15_000

// ThreadComposerDraft is the composer's draft for the chat: whether it holds no text and no image, and ways to put text
// in its place or after it.
export type ThreadComposerDraft = { empty(): boolean; replace(text: string): void; append(text: string): void }

// onEscape does what Esc does in the thread's chat, given whether a picker of the composer is open, and says what that was.
// embedded is a side chat's composer in its tab, which starts no side chat and takes no focus asked for the composer.
type ThreadComposerProps = {
  inputRef: RefObject<ComposerInput | null>
  draftRef: Ref<ThreadComposerDraft>
  reply: string | null
  onReply(text: string | null): void
  thread: Thread
  timeline: Timeline
  events: ChatEvent[]
  embedded?: boolean
  stopping: boolean
  onStop(): void
  onSendNow(id: string): void
  onEscape(picker: boolean): EscapeAction
}

const SEND_LABEL: Record<ComposerAction, string> = { send: 'Send', queue: 'Queue', deny: 'Deny and send', 'deny-child': 'Send to child', stop: 'Stop' }

export function ThreadComposer({ inputRef: input, draftRef, reply, onReply, thread, timeline, events, embedded = false, stopping, onStop, onSendNow, onEscape }: ThreadComposerProps) {
  const { threadDraft, setThreadDraft, setDraftsSeen, setAccess, report, pushToast, sideChats, select } = useOrchestrator('threadDraft', 'setThreadDraft', 'setDraftsSeen', 'setAccess', 'report', 'pushToast', 'sideChats', 'select')
  const { id, capabilities } = thread
  const sideChat = useSideChat()
  const sideReason = embedded ? '' : sideChatReason(thread, events)
  const attachedIds = useAttached(id)
  const attached = embedded ? [] : sideChats.filter((s) => attachedIds.includes(s.id))
  const [current, setCurrent] = useState(() => threadDraft(id))
  const latest = useRef(current)
  const latestReply = useRef(reply)
  latestReply.current = reply
  const [sending, setSending] = useState(false)
  const pending = usePendingImages(id)
  const [caret, setCaret] = useState({ before: '', after: '' })
  const [cursor, setCursor] = useState(-1)
  const [dismissed, setDismissed] = useState(false)
  const listFiles = useCallback((query: string) => api.chatFiles(id, query), [id])
  const pickList = usePromptPicks({
    input,
    caret,
    off: dismissed,
    commands: [...(embedded || !capabilities.fork ? [] : sideChatCommands(sideReason)), ...(capabilities.fastMode ? fastCommands() : []), ...(capabilities.signIn ? authCommands() : []), ...timeline.commands.filter((c) => c.name !== 'fast' && !(capabilities.signIn && authCommand(`/${c.name}`)))],
    noCommands: 'Commands load when the thread starts',
    listFiles,
    onPicked: () => setCursor(-1),
  })

  const update = useCallback(
    (next: ThreadDraft) => {
      if (next.seen !== latest.current.seen) setDraftsSeen(id, next.seen)
      latest.current = next
      setCurrent(next)
      setThreadDraft(id, next.draft)
    },
    [id, setThreadDraft, setDraftsSeen],
  )

  const history = usePromptHistory({
    input,
    thread: id,
    items: timeline.items,
    value: current.draft,
    pending: timeline.pending !== null,
    attachments: pending.images.length,
    menuOpen: pickList !== null,
    onRecall: (draft) => update({ ...latest.current, draft }),
  })

  useEffect(() => {
    const unseen = unseenDrafts(events, latest.current.seen)
    if (unseen.length === 0) return
    update({ draft: unseen.reduce((d, e) => appendText(d, e.text ?? ''), latest.current.draft), seen: unseen[unseen.length - 1].seq })
  }, [events, update])

  const focusInput = useCallback(() => input.current?.focus(), [])
  useFocusRequest('composer', focusInput, !embedded)

  useImperativeHandle(
    draftRef,
    () => ({
      empty: () => latest.current.draft.text.trim() === '' && pending.images.length === 0,
      replace: (text: string) => {
        update({ ...latest.current, draft: draftOf(fromMarkdown(text)) })
        input.current?.focus()
      },
      append: (text: string) => {
        update({ ...latest.current, draft: appendText(latest.current.draft, text) })
        input.current?.focus()
      },
    }),
    [update, pending.images.length],
  )

  const empty = current.draft.text.trim() === '' && pending.images.length === 0
  const asking = useOrchestratorSelector((a) => questionDescendant(id, a.threads, a.pending))
  const action = composerAction(timeline, empty, asking !== undefined)
  // A message typed while a descendant's question waits goes to that descendant, and the composer names it.
  const to = asking !== undefined && timeline.pending === null ? asking : null
  const agents = useOrchestratorSelector((a) => a.agents)
  const agent = agentNamed(agents, thread.provider)
  const hasFast = capabilities.fastMode && supportsFast(agent, thread.model)
  const fastNote = fastModeNote(events, thread.fast && hasFast, thread.providerLabel)

  // fast is the mode as the app sets it, so /fast reads it from the row.
  const setFast = (on: boolean) => report(() => api.setFast(id, on))

  const shownModel = modelAlias(agent, thread.model)
  const setModel = (model: string) =>
    report(async () => {
      if (model === shownModel) return
      const next = agentOf(agents, model)
      if (next && next.provider !== thread.provider && !(await askConfirm(changeAgentRequest(thread.providerLabel, next, model))).ok) return
      await api.setModel(id, model)
    })
  const busy = [timeline.turnOpen, timeline.pending !== null, timeline.agentsRunning] as const

  // /fast sets fast mode through the app and goes to no one else: Claude refuses to turn it on for a host like this one.
  const sendFast = (on: boolean) => {
    update({ ...latest.current, draft: EMPTY_DRAFT })
    if (on && !hasFast) {
      pushToast({ tone: 'warning', text: 'Fast mode not turned on', detail: `${modelName(agent, thread.model) || 'This model'} has no fast mode.` })
      return
    }
    report(async () => {
      await api.setFast(id, on)
      pushToast({ tone: 'success', text: on ? 'Fast mode on' : 'Fast mode off' })
    })
  }

  // /login and /logout are the app's for an agent it signs in to, whose headless run refuses both.
  const sendAuth = (to: 'login' | 'logout') => {
    update({ ...latest.current, draft: EMPTY_DRAFT })
    if (to === 'login') openSignIn()
    else
      report(async () => {
        if (await signOut()) pushToast({ tone: 'success', text: 'Signed out of Claude' })
      })
  }

  // /side and /btw start a side chat with the rest of the message, and the images, as its first message. The side chats
  // added to the message go with it, and come back to the composer if it does not go.
  const send = () => {
    const typed = sendText(latest.current.draft.text)
    const images = pending.images
    if (sending || (typed.trim() === '' && images.length === 0)) return
    const fastTo = images.length === 0 ? fastCommand(typed, thread.fast) : null
    if (fastTo !== null) {
      sendFast(fastTo)
      return
    }
    const authTo = capabilities.signIn && images.length === 0 ? authCommand(typed) : null
    if (authTo !== null) {
      sendAuth(authTo)
      return
    }
    const question = embedded ? null : sideChatQuestion(typed)
    if (question !== null && sideReason) {
      pushToast({ tone: 'warning', text: 'Side chat not started', detail: sideReason })
      return
    }
    const prefix = reply === null ? '' : replyPrefix(reply)
    const child = question === null ? to : null
    const target = child?.id ?? id
    const withSideChats = question === null && target === id ? attached.map((s) => s.id) : []
    setSending(true)
    const release = setTimeout(() => setSending(false), sendWait)
    const sent = latest.current.draft
    update({ ...latest.current, draft: EMPTY_DRAFT })
    pending.clear()
    onReply(null)
    if (withSideChats.length > 0) setAttached(id, [])
    report(async () => {
      try {
        if (question !== null) await sideChat.start(id, question === '' ? '' : prefix + question, images)
        else {
          const { notice } = await api.chatSend(target, prefix + typed, images.map(({ base64, mime }) => ({ base64, mime })), withSideChats)
          if (notice) pushToast({ tone: 'warning', text: notice })
          if (child) pushToast({ tone: 'success', text: `Sent to ${child.title}`, action: { label: 'Open', run: () => select(child.id) } })
        }
      } catch (err) {
        const now = latest.current.draft
        if (typed.trim() !== '') update({ ...latest.current, draft: now.text.trim() === '' ? sent : appendText(now, typed) })
        pending.restore(images)
        if (reply !== null && latestReply.current === null) onReply(reply)
        if (withSideChats.length > 0) setAttached(id, [...new Set([...withSideChats, ...attachedTo(id)])])
        throw err
      } finally {
        clearTimeout(release)
        setSending(false)
      }
    })
  }

  const highlighted = pickList ? pickCursor(cursor, pickList.rows.length) : -1

  const onKeyDown = (e: KeyboardEvent) => {
    const step = pickList && pickListKey(e.key, pickList.rows.length, highlighted)
    if (step) {
      e.preventDefault()
      if ('pick' in step) pickList?.pick(step.pick)
      else setCursor(step.move)
      return
    }
    history.onKeyDown(e)
    if (e.defaultPrevented || e.key !== 'Escape') return
    const done = onEscape(pickList !== null)
    if (done === 'close-picker') {
      e.preventDefault()
      e.stopPropagation()
      setDismissed(true)
    }
    if (done === 'blur') input.current?.blur()
  }

  return (
    <Composer
      inputRef={input}
      value={current.draft}
      label="Message"
      placeholder={to ? `Or message ${to.title}…` : undefined}
      canSend={!empty}
      sendLabel={SEND_LABEL[action]}
      sendText={
        action === 'deny-child' ? (
          <>
            <CornerDownRight size={14} aria-hidden="true" />
            {SEND_LABEL[action]}
          </>
        ) : action === 'deny' ? (
          SEND_LABEL[action]
        ) : undefined
      }
      drawer={pickList && <ComposerPickList label={pickList.label} rows={pickList.rows} cursor={highlighted} empty={pickList.empty} onPick={pickList.pick} />}
      banner={
        (reply !== null || timeline.queued.length > 0 || fastNote !== '') && (
          <>
            {fastNote !== '' && (
              <p className="flex items-center gap-2 px-3 py-1.5 text-small text-soft">
                <Zap size={12} aria-hidden="true" className="flex-none" />
                <span className="min-w-0 flex-1">{fastNote}</span>
              </p>
            )}
            {reply !== null && (
              <div className="flex items-center gap-2 px-3 py-1.5 text-small text-soft">
                <span className="min-w-0 flex-1 truncate">Replying to: {replyLabel(reply)}</span>
                <button className="btn btn-ghost h-5 px-1" aria-label="Cancel reply" onClick={() => onReply(null)}>
                  <X size={12} aria-hidden="true" />
                </button>
              </div>
            )}
            {timeline.queued.length > 0 && <ChatQueued agentLabel={thread.providerLabel} queued={timeline.queued} stopping={stopping || thread.start !== ''} onSendNow={onSendNow} />}
          </>
        )
      }
      attachments={
        (attached.length > 0 || pending.images.length > 0) && (
          <div className="flex min-w-0 flex-col gap-2">
            {attached.length > 0 && (
              <div className="flex min-w-0 flex-wrap gap-1.5">
                {attached.map((s) => (
                  <SideChatChip key={s.id} title={s.title} onOpen={() => sideChat.open(id, s.id)} onRemove={() => detach(id, s.id)} />
                ))}
              </div>
            )}
            {pending.images.length > 0 && <NoteImages urls={pending.images.map((i) => i.preview)} attachedTo="message" onRemove={pending.remove} />}
          </div>
        )
      }
      left={<AttachImages pending={pending} />}
      right={
        <ComposerModelChip
          agent={thread}
          model={shownModel}
          effort={thread.effort}
          fast={thread.fast}
          access={thread.grant || thread.access}
          accessOff={thread.grant ? ORCHESTRATOR_ACCESS : changeDisabled('access', ...busy)}
          modelOff={changeDisabled('the model', ...busy)}
          keepsAgent={embedded}
          grants={thread.grant !== ''}
          onModel={setModel}
          onEffort={(effort) => report(() => api.setEffort(id, effort))}
          onFast={capabilities.fastMode ? setFast : undefined}
          onAccess={(next) => report(() => setAccess(id, next))}
        />
      }
      sending={sending}
      stop={action === 'stop' && !sending ? { stopping, onStop } : undefined}
      onChange={(next) => {
        history.edited(next.text)
        update({ ...latest.current, draft: next })
        setCursor(-1)
        setDismissed(false)
      }}
      onCaret={(before, after) => setCaret((caret) => (caret.before === before && caret.after === after ? caret : { before, after }))}
      onKeyDown={onKeyDown}
      onAttach={pending.attach}
      onSend={send}
    />
  )
}
