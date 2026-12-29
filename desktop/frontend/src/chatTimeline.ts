import { thoughtLine } from './chatThought.ts'
import type { Access, ChatEvent, Pending, ThreadAgent } from './types'

// Command is one slash command, as Claude lists them in a commands event.
export type Command = { name: string; description: string; argumentHint: string; builtin?: boolean; aliases?: string[] }

// A step is one thing a fold holds, in the order it came: a tool call, text Claude wrote between calls, or a thinking
// block, live while it streams.
export type WorkStep = { kind: 'call'; call: ToolCall } | { kind: 'note'; key: string; text: string } | { kind: 'thought'; key: string; text: string; live: boolean }

export type ToolCall = { id: string; tool: string; input: unknown; result: string | null; error: boolean; answer?: 'allow' | 'deny' }

// AgentState is where a subagent is: at work, done, failed, or stopped, by the owner or by its Claude's exit.
export type AgentState = 'running' | 'done' | 'failed' | 'stopped'

// AgentItem is an Agent call of the thread's own Claude and what its subagent did: its tool calls, thinking and text,
// and its report once it ends. turn is the key of the turn that made the call; type is the subagent's type, '' for the
// default one. prompt and model are what the call gave the subagent, '' when it gave none.
export type AgentItem = { kind: 'agent'; key: string; id: string; turn: string; description: string; type: string; prompt: string; model: string; startedAt: number; endedAt: number | null; state: AgentState; tools: number; steps: WorkStep[]; result: string | null }

// Ask is a question Claude puts to the user, or a plan it asks the user to approve. request is the approval that
// answers it, '' until Claude asks for one. answers is what a question was answered with, by question, once known.
export type Ask = { key: string; at: number; id: string; input: unknown; request: string; answer?: 'allow' | 'deny'; answers: Record<string, string> | null; expired: boolean; result: string | null }

// ChildItem is a delegate call of the thread's Claude: the child thread it started, by the id the call's result gives,
// '' until the result comes. A failed call shows as a tool row; error marks one that failed after its turn ended, and
// expired one that never got its result: Claude's turn ended, or Claude stopped, while the call ran.
export type ChildItem = { kind: 'child'; key: string; at: number; call: string; child: string; title: string; error: boolean; expired: boolean }

// MediaItem is a show call or a browser screenshot of the thread's Claude whose result names the evidence it filed. It
// shows as a card when the thread's evidence holds the item, and as the call's own tool row when it does not.
export type MediaItem = { kind: 'media'; key: string; at: number; call: ToolCall; id: string }

export type TimelineItem =
  // forkAt is the uuid of the reply before the message, which a fork from the message continues from; '' when none or
  // when the reply is from before the last compaction. uuid is the message's own in Claude's conversation, which an
  // edit from the message rewinds to; '' for the text of a denial, which Claude holds as no message, and for a message
  // from before the last compaction. from is the thread that sent it, missing for the owner's.
  | { kind: 'user'; key: string; at: number; id: string; uuid: string; text: string; files: string[]; forkAt: string; from?: string }
  // childResult is a child's result, as the app marks it, with the child's bare words.
  | { kind: 'childResult'; key: string; at: number; child: string; text: string }
  // uuid is that of the reply's last logged block, which a fork from the reply ends at; '' when none or when the reply
  // is from before the last compaction. at is when its last block came. ended is set on the reply a turn stopped or
  // failed on: the turn's last part.
  | { kind: 'reply'; key: string; at: number; id: string; uuid: string; text: string; streaming: boolean; ended?: TurnEnd; apiError?: string }
  // work is a finished turn's fold, or in the turn that runs each run of its calls and thoughts, endedAt null.
  | { kind: 'work'; key: string; startedAt: number; endedAt: number | null; calls: ToolCall[]; steps: WorkStep[] }
  // working heads the turn that runs with how long it has worked, where its fold shows once it ends.
  | { kind: 'working'; key: string; startedAt: number }
  // thinking ends the turn that runs while no reply streams and nothing waits on the owner: Claude thinks, a call runs,
  // or the subagents it left running after its reply work. since is when Claude's last logged step came, which the
  // log keeps, so a chat read again counts from the same time; null when the row shows no time.
  | { kind: 'thinking'; key: string; label: string; since: number | null }
  // startFailed is the reason a new thread's start failed, or that the owner cancelled it, in the working row's place, with a retry.
  | { kind: 'startFailed'; key: string; text: string; cancelled: boolean }
  // setup is the project's set-up command of a new worktree: running quietly, or failed with its terminal to open.
  | { kind: 'setup'; key: string; text: string; failed: boolean; shell: string }
  | { kind: 'approval'; key: string; at: number; request: string; tool: string; input: unknown; notes: string[]; reason: string; expired: boolean }
  | ({ kind: 'question' } & Ask)
  | ({ kind: 'plan' } & Ask)
  | { kind: 'notice'; key: string; at: number; text: string; error: boolean }
  // restart is the thread starting again with a new access, which the owner asked for.
  | { kind: 'restart'; key: string; at: number; access: Access }
  // nowOn is a change of the thread's model, which the owner asked for, with the agent that runs it.
  | { kind: 'nowOn'; key: string; at: number; provider: string; providerLabel: string; model: string }
  | AgentItem
  | ChildItem
  | MediaItem
  | { kind: 'forkedFrom'; key: string; source: string }
  | { kind: 'forked'; key: string; fork: string; title: string }
  // lineage heads a delegated child's chat with the thread that started it.
  | { kind: 'lineage'; key: string; parent: string; title: string }
  // childAsk is what a descendant waits on the owner for, at the end of its ancestor's chat, answered from there.
  | { kind: 'childAsk'; key: string; child: string }

// TurnEnd is how a turn ended that did not finish: stopped by the owner or Claude's exit, or failed.
export type TurnEnd = 'stopped' | 'failed'

export type QueuedMessage = { id: string; text: string; files: string[] }

// agentsRunning is whether a subagent still works, which it does in the background after the turn that started it.
// sending is whether messages a Send now stopped the turn for still wait for Claude to take them in.
export type Timeline = { items: TimelineItem[]; queued: QueuedMessage[]; turnOpen: boolean; sending: boolean; agentsRunning: boolean; pending: Pending | null; commands: Command[] }

type Notice = Extract<TimelineItem, { kind: 'notice' }>
type Restart = Extract<TimelineItem, { kind: 'restart' }>
type NowOn = Extract<TimelineItem, { kind: 'nowOn' }>
type ApprovalItem = Extract<TimelineItem, { kind: 'approval' }>
type AskItem = Extract<TimelineItem, { kind: 'question' | 'plan' }>
type Reply = { kind: 'reply'; key: string; at: number; id: string; uuid: string; blocks: string[]; apiError?: string }
type ReplyItem = Extract<TimelineItem, { kind: 'reply' }>
type MessageItem = Extract<TimelineItem, { kind: 'user' | 'childResult' }>
type Thought = { kind: 'thought'; key: string; id: string; text: string }
// A part is one thing a turn holds, in the order it came.
type Part = Reply | Thought | { kind: 'call'; call: ToolCall } | AskItem | ApprovalItem | AgentItem | ChildItem | MediaItem
// A delegation is a delegate call: its card, the call it turns back into if it fails, and the turn that made it.
type Delegation = { item: ChildItem; call: ToolCall; turn: Turn }
// An approval answers an ask, or else shows as an item of its own, next to the call it is for when there is one. agent
// is the Agent call of the subagent that asks, whose row the item shows after.
type Approval = { request: string; tool: string; ask?: AskItem; call?: ToolCall; item?: ApprovalItem; answered: boolean; agent?: string }
// unsent holds the not-sent notices logged during the turn: the host drops a message before the turn ends, and the
// notice shows after the turn's own. steppedAt is when Claude's last logged step of the turn came: a message, a thought,
// a call or its result, or the owner's answer it goes on from.
type Turn = { key: string; startedAt: number; steppedAt: number; parts: Part[]; approvals: Approval[]; unsent: Notice[] }

// One empty list for every message without images keeps a memoised row from rendering again.
const noFiles: string[] = []
const noNotes: string[] = []

// turnError is why Claude says a turn failed, without the diagnostic lines it adds for its own use; '' when none.
const turnError = (errors = '') => errors.split('\n').filter((line) => !line.startsWith('[ede_diagnostic]')).join('\n').trim()

const askKinds: Record<string, 'question' | 'plan'> = { AskUserQuestion: 'question', ExitPlanMode: 'plan' }

// Claude starts a subagent with its Agent tool, which older versions call Task.
const agentTools = new Set(['Agent', 'Task'])
// A subagent of the general type is not named by its type.
const defaultAgentType = 'general-purpose'

// delegateTool is the orchestrator tool that starts a child thread.
const delegateTool = 'mcp__orchestrator__delegate'
// The app starts each text it writes to Claude with this, so Claude does not take it for the owner's.
const appPrompt = 'APPLICATION_PROMPT: '

const fromApp = (text: string) => (text.startsWith(appPrompt) ? text.slice(appPrompt.length) : text)

// shownText is what the chat shows of a message: a thread's bare words, which its text frames for Claude, else its text
// without the app's mark.
const shownText = (e: ChatEvent) => e.body ?? fromApp(e.text ?? '')

const childTitle = (input: unknown) => {
  const { title, task } = (input ?? {}) as { title?: unknown; task?: unknown }
  if (typeof title === 'string' && title.trim() !== '') return title.trim()
  return (typeof task === 'string' && firstLine(task)) || 'Child thread'
}

// mediaTools are the orchestrator tools that file evidence: show, and browser, whose screenshot does.
const mediaTools = new Set(['mcp__orchestrator__show', 'mcp__orchestrator__browser'])

// evidenceOf is the id of the evidence item a call filed, from its result; '' for any other call, a failed one and one
// of an older log, whose result names none.
export const evidenceOf = (call: Pick<ToolCall, 'tool' | 'result' | 'error'>): string => (!call.error && mediaTools.has(call.tool) ? /^filed as evidence ([0-9a-f]{16})\b/.exec(call.result ?? '')?.[1] ?? '' : '')

// childOf is the id of the child a delegate call started, from its result; '' when the result holds none.
const childOf = (result = '') => {
  try {
    const id = (JSON.parse(result) as { id?: unknown } | null)?.id
    return typeof id === 'string' ? id : ''
  } catch {
    return ''
  }
}

const agentOf = (input: unknown) => {
  const { description, subagent_type: type, prompt, model } = (input ?? {}) as { description?: unknown; subagent_type?: unknown; prompt?: unknown; model?: unknown }
  return {
    description: typeof description === 'string' && description !== '' ? description : 'Subagent',
    type: typeof type === 'string' && type !== defaultAgentType ? type : '',
    prompt: typeof prompt === 'string' ? prompt : '',
    model: typeof model === 'string' ? model : '',
  }
}

// approvalKind is what an approval for the tool asks of the user: to let a tool run, to answer a question or to
// approve a plan.
export const approvalKind = (tool: string): Pending['kind'] => askKinds[tool] ?? 'tool'

const answersOf = (input: unknown): Record<string, string> | null => {
  const answers = (input as { answers?: unknown } | null)?.answers
  return answers && typeof answers === 'object' ? (answers as Record<string, string>) : null
}

// LoggedTimeline is what a thread's logged events make of its chat, before the text streamed since: the items of the
// turns that ended, the turn that runs, and what the chat waits on. liveTimeline never changes it, so a streamed delta,
// which logs nothing, builds again only the turn that runs.
export type LoggedTimeline = {
  items: TimelineItem[]
  running: Turn | null
  // The subagents' approvals that wait, oldest first, each with the Agent call of the subagent that asks.
  agentAsks: { agent: string; item: ApprovalItem }[]
  waiting: Approval | null
  interrupted: boolean
  // The subagents a turn that ended waits on before Claude's next turn goes on with it.
  subagents: number
  // When the last event came: the time of a reply that has only streamed so far.
  lastAt: number
} & Pick<Timeline, 'queued' | 'turnOpen' | 'sending' | 'agentsRunning' | 'commands'>

// buildTimeline turns a thread's logged events, and the text its messages and their thinking have streamed so far,
// into what its chat shows. thread is the thread's id, for the pending approval.
export function buildTimeline(events: ChatEvent[], live: Record<string, string>, thread = '', thinking: Record<string, string> = {}): Timeline {
  return liveTimeline(loggedTimeline(events), live, thread, thinking)
}

// began is where the conversation of the thread's agent begins in its events: at the latest fresh start of that agent, so
// that a change to another agent that failed does not count, and at 0 in a thread that never changed its agent.
export const began = (events: ChatEvent[], provider: string): number => Math.max(events.findLastIndex((e) => e.kind === 'start' && e.fresh === true && e.provider === provider), 0)

// loggedTimeline builds the logged part. agent is the thread's, which ran what comes before the first start: a fork's
// chat may have none of its source's.
export function loggedTimeline(events: ChatEvent[], agent: Pick<ThreadAgent, 'provider' | 'providerLabel'> = { provider: '', providerLabel: 'Claude' }): LoggedTimeline {
  let runLabel = agent.providerLabel
  const items: TimelineItem[] = []
  const calls = new Map<string, ToolCall>()
  const asks = new Map<string, AskItem>()
  const approvals = new Map<string, Approval>()
  const requested = new Set<ToolCall>()
  const queued = new Map<string, QueuedMessage>()
  // A Send now interrupts the turn so that Claude takes in the messages queued at the interrupt. From the end of that
  // turn until Claude echoes each one, logs it unsent or ends its run, it shows as sent and keeps the turn open.
  let sendNow: string[] | null = null
  const sending = new Map<string, MessageItem>()
  const agents = new Map<string, AgentItem>()
  const delegations = new Map<string, Delegation>()
  // The calls each subagent makes, by call, to the Agent call of the subagent.
  const agentOfCall = new Map<string, string>()
  // Every approval, oldest first. One waits until it is answered, Claude withdraws it, its call has its result, the
  // subagent that asks ends or its Claude goes, never only until its turn ends: a subagent in the background asks past
  // the turn that started it.
  const asked: Approval[] = []
  let commands: Command[] = []
  let turn: Turn | null = null
  let interrupted = false
  // The tasks Claude runs in the background: Claude's id for each, the call that started it, '' for one only Claude's
  // list names so far, and whether it is work, which only a subagent is: a shell may be a server that never ends, and
  // a monitor may watch with no end. While a task that is work runs, or until Claude has told of the end of the last
  // one in a turn of its own, the turns are one piece of work: the turn rests at its end, from held, and Claude's next
  // turn goes on with it.
  const tasks: { id: string; call: string; works: boolean }[] = []
  const taskOf = (e: ChatEvent) => tasks.findIndex((t) => (t.call !== '' && t.call === e.parent) || (!!e.id && t.id === e.id))
  const working = () => tasks.some((t) => t.works)
  let held: number | null = null
  // Claude resumes a compacted conversation from its last compaction and cannot find a message before it, and an agent
  // holds none from before the thread changed to it, so no fork ends at one.
  const lost = Math.max(events.findLastIndex((e) => e.kind === 'compact'), began(events, agent.provider) - 1)
  const denials = new Set<string>()
  // The latest change of the model, until its run answers: one that never does did not start.
  let change: NowOn | null = null

  const open = (e: ChatEvent): Turn => {
    held = null
    turn ??= { key: (e.kind === 'user' && e.id) || `seq-${e.seq}`, startedAt: e.at, steppedAt: e.at, parts: [], approvals: [], unsent: [] }
    turn.steppedAt = e.at
    return turn
  }

  const unsent = (id: string, text: string, at: number, error = false): Notice => {
    queued.delete(id)
    sending.delete(id)
    return { kind: 'notice', key: `unsent-${id}`, at, text: `Not sent: ${firstLine(text)}`, error }
  }

  // close folds the turn into the items, then its notice and its not-sent notices, and gives back the approvals it
  // left unanswered.
  const close = (endedAt: number, notice: Notice | Restart | null = null, ended?: TurnEnd): Approval[] => {
    const t = turn as Turn | null
    turn = null
    held = null
    if (t) items.push(...folded(t, endedAt, ended))
    if (notice) items.push(notice)
    if (t) items.push(...t.unsent)
    return t?.approvals.filter((a) => !a.answered) ?? []
  }

  // expire marks each approval that waits and matches as one that can no longer be answered.
  const expire = (match: (a: Approval) => boolean) => {
    for (const a of asked) {
      if (a.answered || !match(a)) continue
      if (a.ask) a.ask.expired = true
      if (a.item) a.item.expired = true
    }
  }

  // expireDelegations marks each delegate call that has no result as one that will get none: the turn that made it
  // ended, or Claude stopped.
  const expireDelegations = () => {
    for (const d of delegations.values()) if (d.call.result === null) d.item.expired = true
  }

  // stopAgents stops each subagent still at work: its Claude is gone, and nothing it asked can be answered.
  const stopAgents = (at: number) => {
    for (const a of agents.values()) if (a.state === 'running') Object.assign(a, { state: 'stopped', endedAt: at })
    expire(() => true)
  }

  // subagent adds what a subagent did to its Agent call's item, never to the turn: a subagent in the background goes on
  // after the turn that started it ends. A subagent of a subagent shows as its parent's call.
  const subagent = (e: ChatEvent, a: AgentItem) => {
    switch (e.kind) {
      case 'message':
        a.steps.push({ kind: 'note', key: `note-${e.seq}`, text: e.text ?? '' })
        return
      case 'thought':
        a.steps.push({ kind: 'thought', key: `thought-${e.seq}`, text: e.text ?? '', live: false })
        return
      case 'tool_use': {
        const call: ToolCall = { id: e.id || `seq-${e.seq}`, tool: e.tool ?? '', input: e.input, result: null, error: false }
        calls.set(call.id, call)
        agentOfCall.set(call.id, a.id)
        a.steps.push({ kind: 'call', call })
        a.tools++
        return
      }
    }
  }

  // delegated takes a delegate call's result: the child it started, or its error, which turns the card back into the
  // call's tool row while its turn runs. A result that comes after its turn ended is the call's answer all the same.
  const delegated = (d: Delegation, e: ChatEvent) => {
    d.call.result = e.text ?? ''
    d.item.expired = false
    if (!e.error) {
      d.item.child = childOf(e.text)
      return
    }
    d.call.error = true
    const at = turn === d.turn ? d.turn.parts.indexOf(d.item) : -1
    if (at >= 0) d.turn.parts[at] = { kind: 'call', call: d.call }
    else d.item.error = true
  }

  // agentApproval keeps a subagent's approval for its call, apart from the turns. A subagent of a subagent asks under
  // its parent's row, as its other events show.
  const agentApproval = (e: ChatEvent, asker: string) => {
    let agent = asker
    while (!agents.has(agent) && agentOfCall.has(agent)) agent = agentOfCall.get(agent) ?? ''
    const a: Approval = { request: e.id ?? '', tool: e.tool ?? '', call: calls.get(e.parent ?? ''), answered: false, agent }
    a.item = approvalItem(e)
    approvals.set(a.request, a)
    asked.push(a)
  }

  // unchange takes back the change of the model whose run did not start.
  const unchange = () => {
    if (change) items.splice(items.indexOf(change), 1)
    change = null
  }

  events.forEach((e, i) => {
    // A log from before the host named the subagent that asks names only the call.
    const asker = e.kind === 'approval' ? e.agent || agentOfCall.get(e.parent ?? '') : undefined
    if (asker) {
      agentApproval(e, asker)
      return
    }
    // A subagent's tool result finds its call as any other does, its tasks are the thread's, and the owner's message
    // that answers its approval is the owner's.
    if (e.agent && e.kind !== 'tool_result' && e.kind !== 'task_start' && e.kind !== 'task_end' && e.kind !== 'user') {
      const a = agents.get(e.agent)
      if (a) subagent(e, a)
      return
    }
    switch (e.kind) {
      case 'user': {
        // A message Claude takes in while it works splits the turn there. One that only answers subagents' approvals
        // goes to them and starts no turn of the thread's own.
        const running = turn !== null && held === null
        const left = close(held ?? e.at)
        if (e.id) queued.delete(e.id)
        if (e.id) sending.delete(e.id)
        const forkAt = items.findLast((i): i is ReplyItem => i.kind === 'reply')?.uuid ?? ''
        const uuid = e.parent || i <= lost ? '' : (e.id ?? '')
        if (e.parent && e.id) denials.add(e.id)
        change = null
        items.push(messageItem(e, uuid, forkAt))
        if (!e.agent || running) open(e).approvals.push(...left)
        return
      }
      // A note the app wrote before the agent ran, as that origin could not be reached.
      case 'note':
        items.push(noticeOf(e, e.text ?? '', false))
        return
      case 'queued':
        if (e.id) queued.set(e.id, { id: e.id, text: shownText(e), files: e.files ?? [] })
        return
      // An unsent error is a message a Claude that failed at its start never read, sent or queued.
      case 'unsent': {
        const text = queued.get(e.id ?? '')?.text ?? sending.get(e.id ?? '')?.text
        if (!e.id || (text === undefined && !e.error)) return
        const notice = unsent(e.id, text ?? shownText(e), e.at, e.error)
        if (turn) turn.unsent.push(notice)
        else items.push(notice)
        return
      }
      case 'message': {
        const t = open(e)
        const id = e.id || `seq-${e.seq}`
        const uuid = i > lost ? (e.uuid ?? '') : ''
        const reply = t.parts.find((p): p is Reply => p.kind === 'reply' && p.id === id)
        if (reply) {
          reply.blocks.push(e.text ?? '')
          reply.uuid = uuid || reply.uuid
          reply.at = e.at
          if (e.apiError) reply.apiError = e.apiError
        } else t.parts.push({ kind: 'reply', key: `reply-${id}`, at: e.at, id, uuid, blocks: [e.text ?? ''], ...(e.apiError ? { apiError: e.apiError } : {}) })
        return
      }
      case 'thought': {
        const t = open(e)
        const id = e.id || `seq-${e.seq}`
        t.parts.push({ kind: 'thought', key: thoughtKey(t, id), id, text: e.text ?? '' })
        return
      }
      case 'tool_use': {
        const t = open(e)
        const id = e.id || `seq-${e.seq}`
        if (agentTools.has(e.tool ?? '')) {
          const a: AgentItem = { kind: 'agent', key: `agent-${id}`, id, turn: t.key, ...agentOf(e.input), startedAt: e.at, endedAt: null, state: 'running', tools: 0, steps: [], result: null }
          agents.set(id, a)
          t.parts.push(a)
          return
        }
        if (e.tool === delegateTool) {
          const item: ChildItem = { kind: 'child', key: `child-${id}`, at: e.at, call: id, child: '', title: childTitle(e.input), error: false, expired: false }
          delegations.set(id, { item, call: { id, tool: delegateTool, input: e.input, result: null, error: false }, turn: t })
          t.parts.push(item)
          return
        }
        const kind = askKinds[e.tool ?? '']
        if (kind) {
          const ask: AskItem = { kind, key: `${kind}-${id}`, at: e.at, id, input: e.input, request: '', answers: null, expired: false, result: null }
          asks.set(id, ask)
          t.parts.push(ask)
          return
        }
        const call: ToolCall = { id, tool: e.tool ?? '', input: e.input, result: null, error: false }
        calls.set(id, call)
        t.parts.push({ kind: 'call', call })
        return
      }
      case 'tool_result': {
        const d = delegations.get(e.parent ?? '')
        if (d) {
          delegated(d, e)
          return
        }
        // An Agent call's own result says only that its subagent started, or holds its report in a frame: the
        // subagent's end says the rest. A failed call started none.
        const a = agents.get(e.parent ?? '')
        if (a?.state === 'running' && e.error) Object.assign(a, { state: 'failed', endedAt: e.at, result: e.text ?? '' })
        if (e.parent) expire((w) => w.call?.id === e.parent || w.ask?.id === e.parent || w.agent === e.parent)
        const call = calls.get(e.parent ?? '')
        if (call) {
          Object.assign(call, { result: e.text ?? '', error: e.error ?? false })
          const id = evidenceOf(call)
          const at = id ? (turn?.parts.findIndex((p) => p.kind === 'call' && p.call === call) ?? -1) : -1
          if (id && turn && at >= 0) turn.parts[at] = { kind: 'media', key: `media-${call.id}`, at: e.at, call, id }
        }
        if (turn && !e.agent) turn.steppedAt = e.at
        const ask = asks.get(e.parent ?? '')
        if (ask) ask.result = e.text ?? ''
        return
      }
      case 'approval': {
        const t = open(e)
        const a: Approval = { request: e.id ?? '', tool: e.tool ?? '', answered: false }
        const kind = askKinds[a.tool]
        // An approval in an older log names only the tool: it is for the turn's earliest call of it still waiting on one.
        if (kind) a.ask = e.parent ? asks.get(e.parent) : t.parts.find((p): p is AskItem => p.kind === kind && p.request === '' && p.result === null)
        else a.call = e.parent ? calls.get(e.parent) : t.parts.flatMap((p) => (p.kind === 'call' ? [p.call] : [])).find((c) => c.tool === a.tool && c.result === null && !requested.has(c))
        if (a.ask) a.ask.request = a.request
        else {
          if (a.call) requested.add(a.call)
          a.item = approvalItem(e)
          t.parts.push(a.item)
        }
        approvals.set(a.request, a)
        asked.push(a)
        t.approvals.push(a)
        return
      }
      case 'cancel':
        expire((w) => w.request === e.id)
        return
      case 'answer': {
        const a = approvals.get(e.id ?? '')
        if (!a || a.answered) return
        const answer = e.text === 'allow' ? 'allow' : 'deny'
        a.answered = true
        if (a.ask) Object.assign(a.ask, { answer, answers: answersOf(e.input) })
        if (a.call) a.call.answer = answer
        if (turn && a.item && !a.agent) turn.parts = turn.parts.filter((p) => p !== a.item)
        if (turn && !a.agent) turn.steppedAt = e.at
        return
      }
      case 'task_start': {
        const at = taskOf(e)
        if (at < 0) tasks.push({ id: e.id ?? '', call: e.parent ?? '', works: e.tool === 'local_agent' })
        else tasks[at].call ||= e.parent ?? ''
        // Claude wakes a subagent that ended again under its call.
        const a = agents.get(e.parent ?? '')
        if (a && a.state !== 'running') Object.assign(a, { state: 'running', endedAt: null, result: null })
        return
      }
      case 'task_end': {
        // Claude tells of the end of a task of its own that was not stopped in a turn it starts itself.
        const at = taskOf(e)
        if (at >= 0) tasks.splice(at, 1)
        if (at >= 0 && held !== null && !working() && (e.agent || e.stop === 'stopped')) close(held)
        expire((w) => w.agent === e.parent)
        const a = agents.get(e.parent ?? '')
        if (a?.state !== 'running') return
        Object.assign(a, { state: e.stop === 'stopped' ? 'stopped' : e.error ? 'failed' : 'done', endedAt: e.at, result: e.text ?? '' })
        return
      }
      // Claude's whole list of its tasks: one it no longer lists ended with no end the log has, which Claude tells of
      // in no turn.
      case 'tasks': {
        const listed = Array.isArray(e.input) ? (e.input as { id?: unknown; kind?: unknown }[]) : []
        const ids = new Set(listed.map((l) => l.id))
        const wasWorking = working()
        const gone = new Set(tasks.filter((t) => t.id !== '' && t.call !== '' && !ids.has(t.id)).map((t) => t.call))
        expire((w) => w.agent !== undefined && gone.has(w.agent))
        tasks.splice(0, tasks.length, ...tasks.filter((t) => t.id === '' || ids.has(t.id)))
        for (const l of listed) if (typeof l.id === 'string' && !tasks.some((t) => t.id === l.id)) tasks.push({ id: l.id, call: '', works: l.kind === 'local_agent' })
        if (wasWorking && held !== null && !working()) close(held)
        return
      }
      case 'interrupt':
        if (!turn) return
        interrupted = true
        sendNow = e.id ? [...queued.keys()] : null
        return
      case 'turn_end': {
        expireDelegations()
        if (!e.error && turn && working()) {
          held = e.at
          return
        }
        const sent = e.error && interrupted ? (sendNow ?? []).filter((id) => queued.has(id)) : []
        const notice = e.error && sent.length === 0 ? noticeOf(e, interrupted ? 'Stopped' : turnError(e.text) || 'The turn ended with an error', !interrupted) : null
        close(e.at, notice, e.error ? (interrupted ? 'stopped' : 'failed') : undefined)
        const forkAt = items.findLast((i): i is ReplyItem => i.kind === 'reply')?.uuid ?? ''
        for (const id of sent) {
          queued.delete(id)
          const q = events.findLast((l) => l.kind === 'queued' && l.id === id) as ChatEvent
          sending.set(id, messageItem({ ...q, at: e.at }, '', forkAt))
        }
        interrupted = false
        sendNow = null
        return
      }
      case 'exit':
        if (e.error) unchange()
        interrupted = false
        tasks.length = 0
        stopAgents(e.at)
        expireDelegations()
        close(e.at, exitItem(e, runLabel), e.error ? 'failed' : 'stopped')
        // Claude is gone, so a queued message it did not take in will not be sent.
        for (const [id, q] of [...sending, ...queued]) items.push(unsent(id, q.text, e.at))
        return
      // A run whose host was killed logged no exit: its turn and what it waits on end where the next run starts. A start
      // with text is the same run's Claude started again without a flag it did not know, before it read anything.
      case 'start':
        if (e.text) return
        runLabel = e.providerLabel ?? 'Claude'
        interrupted = false
        tasks.length = 0
        stopAgents(e.at)
        expireDelegations()
        close(e.at, null, 'stopped')
        for (const [id, q] of sending) items.push(unsent(id, q.text, e.at))
        // The thread went back to the agent it had.
        if (change && !e.fresh && change.providerLabel !== runLabel) unchange()
        if (e.fresh) commands = []
        if (e.model) {
          change = { kind: 'nowOn', key: `now-on-${e.seq}`, at: e.at, provider: e.provider ?? '', providerLabel: runLabel, model: e.model }
          items.push(change)
        }
        return
      case 'init':
        change = null
        return
      case 'commands':
        change = null
        commands = Array.isArray(e.input) ? e.input.filter((c): c is Command => typeof c?.name === 'string') : []
        return
      // Claude's conversation went back to before the message: it and everything after it are gone from the chat. A
      // rewind waits for the turn's end, so no turn is open.
      case 'rewind': {
        const at = items.findIndex((item) => item.kind === 'user' && item.id === e.id && !denials.has(item.id))
        if (at >= 0) items.length = at
        return
      }
    }
  })

  if ((change as NowOn | null)?.providerLabel !== agent.providerLabel) unchange()

  // A subagent's report is most often its last text, which then shows once.
  for (const a of agents.values()) {
    const last = a.steps.at(-1)
    if (a.result && last?.kind === 'note' && last.text.trim() === a.result.trim()) a.steps.pop()
  }

  const [first] = sending
  const running = (turn as Turn | null) ?? (first ? { key: first[0], startedAt: first[1].at, steppedAt: first[1].at, parts: [], approvals: [], unsent: [] } : null)
  const unanswered = (a: Approval) => !a.answered && !a.ask?.expired && !a.item?.expired
  return {
    items: sending.size > 0 ? [...items, ...sending.values()] : items,
    running,
    agentAsks: asked.flatMap((a) => (a.agent && !a.answered && a.item ? [{ agent: a.agent, item: a.item }] : [])),
    waiting: asked.find(unanswered) ?? null,
    interrupted,
    subagents: held === null ? 0 : tasks.filter((t) => t.works).length,
    lastAt: events.at(-1)?.at ?? 0,
    queued: [...queued.values()],
    turnOpen: running !== null && held === null,
    sending: sending.size > 0,
    agentsRunning: [...agents.values()].some((a) => a.state === 'running'),
    commands,
  }
}

// liveTimeline puts the text the turn that runs has streamed so far, its messages' and their thinking's, on the logged
// timeline, which it leaves as it was.
export function liveTimeline(log: LoggedTimeline, live: Record<string, string>, thread = '', thinking: Record<string, string> = {}): Timeline {
  const { running } = log
  const items = running ? [...log.items, ...unfolded(running, live, thinking, log.lastAt)] : [...log.items]
  // A subagent's approval shows after its row until it is answered, or at the end when the chat has no row for it.
  const unplaced: ApprovalItem[] = []
  for (const a of log.agentAsks.toReversed()) {
    const at = items.findIndex((item) => item.kind === 'agent' && item.id === a.agent)
    if (at >= 0) items.splice(at + 1, 0, a.item)
    else unplaced.unshift(a.item)
  }
  items.push(...unplaced)
  // A subagent's row shows how long it has run, so the row that waits on it shows no time of its own.
  if (running && Object.keys(live).length === 0 && !log.waiting && !log.interrupted) {
    const waits = log.subagents > 0
    items.push({ kind: 'thinking', key: `thinking-${running.key}`, label: waits ? waitingOn(log.subagents) : 'Thinking', since: waits ? null : running.steppedAt })
  }
  return {
    items,
    queued: log.queued,
    turnOpen: log.turnOpen,
    sending: log.sending,
    agentsRunning: log.agentsRunning,
    pending: log.waiting ? pendingOf(thread, log.waiting) : null,
    commands: log.commands,
  }
}

const waitingOn = (subagents: number) => (subagents === 1 ? 'Waiting on a subagent' : `Waiting on ${subagents} subagents`)

// messageItem is a message as the chat shows it: a child's result, as the app marks it, or a message of the owner's or
// a thread's.
function messageItem(e: ChatEvent, uuid: string, forkAt: string): MessageItem {
  const from = e.from ?? ''
  const text = shownText(e)
  if (from && e.result) return { kind: 'childResult', key: `result-${e.id || e.seq}`, at: e.at, child: from, text }
  return { kind: 'user', key: `user-${e.id || e.seq}`, at: e.at, id: e.id ?? '', uuid, text, files: e.files ?? noFiles, forkAt, ...(from ? { from } : {}) }
}

function noticeOf(e: ChatEvent, text: string, error: boolean): Notice {
  return { kind: 'notice', key: `notice-${e.seq}`, at: e.at, text, error }
}

// exitStatus is all the system says of a process that failed, which tells the owner nothing.
const exitStatus = /^(exit status|signal:) /

// exitItem is what the chat shows where a run of the agent ended: a quiet line for a settle or a restart the host made
// itself, and the agent's own failure in red, with its reason when it gave one.
function exitItem(e: ChatEvent, agentLabel: string): Notice | Restart | null {
  // A restart with no access is for a change of the model, which the next start says.
  if (e.stop === 'restart') return !e.text ? null : { kind: 'restart', key: `notice-${e.seq}`, at: e.at, access: e.text as Access }
  if (e.stop === 'settle') return noticeOf(e, 'Asleep', e.error ?? false)
  return noticeOf(e, e.error && e.text && !exitStatus.test(e.text) ? e.text : `${agentLabel} stopped`, e.error ?? false)
}

// thoughtKey is the key of the next thought of message id in the turn, the same while it streams and once logged.
const thoughtKey = (turn: Turn, id: string) => `thought-${id}-${turn.parts.filter((p) => p.kind === 'thought' && p.id === id).length}`

// folded is a finished turn. When it made tool calls or thought, they and every reply but the last go into one work
// item. A turn that ended unfinished marks its last part, when that is a reply.
function folded(turn: Turn, endedAt: number, ended?: TurnEnd): TimelineItem[] {
  const calls = turn.parts.flatMap((p) => (p.kind === 'call' ? [p.call] : []))
  const endedOn = turn.parts.at(-1)
  const reply = (r: Reply) => replyItem(r, '', r === endedOn ? ended : undefined)
  const work = (steps: WorkStep[]): TimelineItem => ({ kind: 'work', key: `work-${turn.key}`, startedAt: turn.startedAt, endedAt, calls, steps })
  // A turn with nothing to fold keeps its heading in place, so the timeline does not move when it ends.
  if (!turn.parts.some((p) => p.kind === 'call' || p.kind === 'thought')) return [work([]), ...turn.parts.map((p) => (p.kind === 'reply' ? reply(p) : (p as AskItem | ApprovalItem | AgentItem | ChildItem | MediaItem)))]
  const replies = turn.parts.filter((p): p is Reply => p.kind === 'reply')
  const rest = turn.parts.filter((p): p is AskItem | ApprovalItem | AgentItem | ChildItem | MediaItem => p.kind !== 'call' && p.kind !== 'reply' && p.kind !== 'thought')
  const last = replies.at(-1)
  const steps = turn.parts.flatMap((p): WorkStep[] => {
    if (p.kind === 'call') return [{ kind: 'call', call: p.call }]
    if (p.kind === 'thought') return [{ kind: 'thought', key: p.key, text: p.text, live: false }]
    if (p.kind === 'reply' && p !== last) return [{ kind: 'note', key: p.key, text: p.blocks.join('\n\n') }]
    return []
  })
  return [work(steps), ...rest, ...(last ? [reply(last)] : [])]
}

// unfolded is the turn that runs: the working row, under the key of the fold that takes its place when the turn ends,
// then its parts in order, each run of calls and thoughts as one work item, then the thinking and the messages that
// have only streamed so far. A call that waits on its approval shows only as the approval's card. A thought that
// streams shows once it has a line; until then the thinking row stands for it.
function unfolded(turn: Turn, live: Record<string, string>, thinking: Record<string, string>, now: number): TimelineItem[] {
  const out: TimelineItem[] = [{ kind: 'working', key: `work-${turn.key}`, startedAt: turn.startedAt }]
  const asked = new Set(turn.approvals.filter((a) => !a.answered && a.item).map((a) => a.call))
  // line adds a step to the work item the items end with, or to a new one after a reply or a card.
  const line = (step: WorkStep, key: string) => {
    let work = out.at(-1)
    if (work?.kind !== 'work') {
      work = { kind: 'work', key: `work-${key}`, startedAt: turn.startedAt, endedAt: null, calls: [], steps: [] }
      out.push(work)
    }
    work.steps.push(step)
    if (step.kind === 'call') work.calls.push(step.call)
  }
  for (const p of turn.parts) {
    if (p.kind === 'call') {
      if (!asked.has(p.call)) line({ kind: 'call', call: p.call }, p.call.id)
    } else if (p.kind === 'thought') line({ kind: 'thought', key: p.key, text: p.text, live: false }, p.key)
    else out.push(p.kind === 'reply' ? replyItem(p, live[p.id] ?? '') : p)
  }
  for (const [id, text] of Object.entries(thinking)) {
    if (!thoughtLine(text)) continue
    const key = thoughtKey(turn, id)
    line({ kind: 'thought', key, text, live: true }, key)
  }
  for (const [id, text] of Object.entries(live)) {
    if (!turn.parts.some((p) => p.kind === 'reply' && p.id === id)) out.push({ kind: 'reply', key: `reply-${id}`, at: now, id, uuid: '', text, streaming: true })
  }
  return [...out, ...turn.unsent]
}

function replyItem(r: Reply, streamed: string, ended?: TurnEnd): TimelineItem {
  return { kind: 'reply', key: r.key, at: r.at, id: r.id, uuid: r.uuid, text: [...r.blocks, ...(streamed ? [streamed] : [])].join('\n\n'), streaming: streamed !== '', ...(ended ? { ended } : {}), ...(r.apiError ? { apiError: r.apiError } : {}) }
}

const approvalItem = (e: ChatEvent): ApprovalItem => ({ kind: 'approval', key: `approval-${e.id ?? ''}`, at: e.at, request: e.id ?? '', tool: e.tool ?? '', input: e.input, notes: e.notes ?? noNotes, reason: e.text ?? '', expired: false })

// pendingOf describes the approval a thread waits on, as the chat service does.
function pendingOf(thread: string, a: Approval): Pending {
  const raw = a.ask?.input ?? a.item?.input ?? null
  const input = (raw ?? {}) as { command?: string; file_path?: string; path?: string; pattern?: string; url?: string; plan?: string; questions?: { question?: string }[] }
  const kind = approvalKind(a.tool)
  let summary = ''
  if (kind === 'question') summary = input.questions?.[0]?.question ?? ''
  else if (kind === 'plan') summary = firstLine(input.plan ?? '')
  else summary = firstLine([input.command, input.file_path, input.path, input.pattern, input.url].find((s) => typeof s === 'string' && s !== '') ?? '')
  return { id: thread, request: a.request, tool: a.tool, summary, kind, input: raw, inputTooLarge: false, notes: a.item?.notes ?? noNotes, reason: a.item?.reason ?? '' }
}

// sameSteps is whether two builds of the timeline hold the same steps: it is built anew on every streamed delta, so its
// steps are new objects holding the same values.
export function sameSteps(a: WorkStep[], b: WorkStep[]): boolean {
  return a.length === b.length && a.every((s, i) => sameStep(s, b[i]))
}

function sameStep(a: WorkStep, b: WorkStep): boolean {
  if (a.kind === 'note') return b.kind === 'note' && a.text === b.text
  if (a.kind === 'thought') return b.kind === 'thought' && a.key === b.key && a.text === b.text && a.live === b.live
  return b.kind === 'call' && a.call.id === b.call.id && a.call.tool === b.call.tool && a.call.input === b.call.input && a.call.result === b.call.result && a.call.error === b.call.error && a.call.answer === b.call.answer
}

// agentList is the thread's subagents for its list, the newest turn's first and each turn's in the order Claude
// started them.
export function agentList(items: TimelineItem[]): AgentItem[] {
  const turns = new Map<string, AgentItem[]>()
  for (const item of items) if (item.kind === 'agent') turns.set(item.turn, [...(turns.get(item.turn) ?? []), item])
  return [...turns.values()].reverse().flat()
}

export function firstLine(s: string): string {
  return (
    s
      .split('\n')
      .map((line) => line.trim())
      .find((line) => line !== '') ?? ''
  )
}
