import assert from 'node:assert/strict'
import { test } from 'node:test'
import { STATE_LABEL } from './stateMeta.ts'
import { cleanupNote, workingSinceOf, threadGoal, descendantsOf, firstThread, goneThreads, isTopLevel, nextThread, projectCounts, shortAgo, sidebarThreads, sortThreads, splitSideChats, splitSleeping, threadTreeOf, urgentThreads, stateByProject, questionDescendant, waitingDescendants } from './threads.ts'
import type { Project } from './types.ts'
import type { PR, Pending, Thread, State } from './types.ts'

function thread(id: string, state: State, lastEventAt = 0, parent = ''): Thread {
  return {
    id,
    project: 'shop',
    n: 1,
    title: id,
    state,
    detail: '',
    lastEventAt,
    workingSince: 0,
    createdAt: 0,
    issue: 0,
    model: '',
    effort: '',
    fast: false,
    provider: 'claude',
    providerLabel: 'Claude',
    capabilities: { rewindFiles: true, rewindConversation: true, fork: true, fastMode: true, signIn: true, readsUnasked: false },
    branch: '',
    worktree: '',
    pr: null,
    git: null,
    prAttention: '',
    cleanup: '',
    cleanupReason: '',
    browser: false,
    evidence: 0,
    access: 'supervised',
    action: '',
    forkOf: '',
    forkAt: '',
    pin: '',
    parent,
    side: false,
    grant: '',
    tokens: 0,
    cost: 0,
    unpriced: 0,
    memory: 0,
    subagents: 0,
    start: '',
    startError: '',
    firstMessage: '',
    firstFiles: [],
    startQueue: [],
    setup: '',
    setupExit: 0,
    setupShell: '',
    setupProblem: '',
  }
}

test('threads sort by state: attention, working, idle, then settled', () => {
  const sorted = sortThreads([thread('idle', 'idle'), thread('settled', 'settled'), thread('working', 'working'), thread('waiting', 'waiting')])
  assert.deepEqual(
    sorted.map((s) => s.id),
    ['waiting', 'working', 'idle', 'settled'],
  )
})

test('threads keep their order inside a live state', () => {
  const sorted = sortThreads([thread('b', 'working', 1), thread('a', 'working', 2), thread('c', 'idle'), thread('d', 'working', 3)])
  assert.deepEqual(
    sorted.map((s) => s.id),
    ['b', 'a', 'd', 'c'],
  )
})

test('settled threads go last, newest first', () => {
  const sorted = sortThreads([thread('old', 'settled', 1), thread('live', 'idle', 0), thread('new', 'settled', 3), thread('mid', 'settled', 2)])
  assert.deepEqual(
    sorted.map((s) => s.id),
    ['live', 'new', 'mid', 'old'],
  )
})

test("pinned threads go first in the owner's order, whatever their state", () => {
  const pinned = (id: string, state: State, pin: string) => ({ ...thread(id, state), pin })
  const threads = [thread('waiting', 'waiting'), pinned('second', 'idle', 'p'), thread('working', 'working'), pinned('first', 'working', 'g'), pinned('asleep', 'settled', 'c')]
  const tree = threadTreeOf(threads)
  const { live, sleeping } = splitSleeping(sortThreads(threads, tree), tree)
  assert.deepEqual(
    live.map((s) => s.id),
    ['first', 'second', 'waiting', 'working'],
  )
  assert.deepEqual(
    sleeping.map((s) => s.id),
    ['asleep'],
    'a pinned thread that sleeps shows with the sleeping ones',
  )
})

test('sleeping threads go to their own part, but one with a waiting child stays on top', () => {
  const threads = [thread('live', 'idle'), thread('asleep', 'settled', 2), thread('parent', 'settled', 1), thread('child', 'waiting', 0, 'parent')]
  const tree = threadTreeOf(threads)
  const { live, sleeping } = splitSleeping(sortThreads(threads, tree), tree)
  assert.deepEqual(
    live.map((s) => s.id),
    ['parent', 'live'],
  )
  assert.deepEqual(
    sleeping.map((s) => s.id),
    ['asleep'],
  )
})

test('STATE_LABEL names attention', () => {
  assert.equal(STATE_LABEL.waiting, 'Attention')
  assert.equal(STATE_LABEL.working, 'Working')
  assert.equal(STATE_LABEL.idle, 'Idle')
  assert.equal(STATE_LABEL.settled, 'Sleeping')
})

function pullRequest(state: PR['state'], checks: PR['checks']): PR {
  return { number: 91, url: '', state, checks, comments: 0, updatedAt: 0, conflicting: false, title: '', review: '', failedChecks: [], runningChecks: 0, passedChecks: 0, newComments: 0 }
}

test('a thread with a PR shows the PR, toned by its checks', () => {
  const tone = (state: PR['state'], checks: PR['checks']) => threadGoal({ ...thread('t', 'idle'), issue: 444, pr: pullRequest(state, checks) })
  assert.deepEqual(tone('open', 'pending'), { kind: 'pr', number: 91, tone: 'pending' })
  assert.deepEqual(tone('draft', 'none'), { kind: 'pr', number: 91, tone: 'pending' })
  assert.deepEqual(tone('open', 'passing'), { kind: 'pr', number: 91, tone: 'passing' })
  assert.deepEqual(tone('open', 'failing'), { kind: 'pr', number: 91, tone: 'failing' })
  assert.deepEqual(tone('merged', 'passing'), { kind: 'pr', number: 91, tone: 'merged' })
  assert.deepEqual(tone('closed', 'failing'), { kind: 'pr', number: 91, tone: 'closed' })
})

test('a thread with an issue and no PR shows the issue', () => {
  assert.deepEqual(threadGoal({ ...thread('t', 'working'), issue: 389 }), { kind: 'issue', number: 389 })
})

test('a thread with no issue and no PR shows no goal', () => {
  assert.equal(threadGoal(thread('t', 'idle')), null)
})

test('the time since the last event is compact', () => {
  const now = 100 * 24 * 3_600_000
  const minute = 60_000
  assert.equal(shortAgo(0, now), '')
  assert.equal(shortAgo(now - 59_000, now), 'now')
  assert.equal(shortAgo(now + 5_000, now), 'now')
  assert.equal(shortAgo(now - 2 * minute, now), '2m')
  assert.equal(shortAgo(now - 59 * minute, now), '59m')
  assert.equal(shortAgo(now - 60 * minute, now), '1h')
  assert.equal(shortAgo(now - (4 * 60 + 30) * minute, now), '4h')
  assert.equal(shortAgo(now - 24 * 60 * minute, now), '1d')
  assert.equal(shortAgo(now - 6 * 24 * 60 * minute, now), '6d')
  assert.equal(shortAgo(now - 7 * 24 * 60 * minute, now), '1w')
  assert.equal(shortAgo(now - 23 * 24 * 60 * minute, now), '3w')
})

test('a thread is gone when its project\'s new list leaves it out', () => {
  const other = { ...thread('other', 'idle'), project: 'blog' }
  assert.deepEqual(goneThreads([thread('a', 'idle'), thread('b', 'settled'), other], 'shop', [thread('a', 'idle')]), ['b'])
  assert.deepEqual(goneThreads([thread('a', 'idle')], 'shop', [thread('a', 'working'), thread('c', 'idle')]), [])
})

test('children are not in the sidebar', () => {
  const threads = [thread('lead', 'working'), thread('child', 'working', 0, 'lead'), thread('grandchild', 'idle', 0, 'child')]
  assert.deepEqual(
    sidebarThreads(threads, 'shop').map((s) => s.id),
    ['lead'],
  )
  const byId = new Map(threads.map((s) => [s.id, s]))
  assert.equal(isTopLevel(threads[0], byId), true)
  assert.equal(isTopLevel(threads[1], byId), false)
})

test('the sidebar selects the root of an open child', () => {
  const threads = [thread('lead', 'working'), thread('child', 'working', 0, 'lead'), thread('grandchild', 'idle', 0, 'child'), thread('other', 'idle')]
  const top = threadTreeOf(threads).top
  assert.equal(top.get('grandchild')?.id, 'lead')
  assert.equal(top.get('child')?.id, 'lead')
  assert.equal(top.get('other')?.id, 'other')
})

test('a lost child shows', () => {
  const threads = [thread('lead', 'idle'), thread('orphan', 'working', 0, 'deleted-lead')]
  assert.equal(isTopLevel(threads[1], new Map(threads.map((s) => [s.id, s]))), true)
  assert.deepEqual(
    sortThreads(threads).map((s) => s.id),
    ['orphan', 'lead'],
  )
})

test('a waiting grandchild puts its top thread in attention', () => {
  const threads = [thread('busy', 'working'), thread('lead', 'idle'), thread('child', 'working', 0, 'lead'), thread('grandchild', 'waiting', 0, 'child')]
  assert.deepEqual(
    sortThreads(threads).map((s) => s.id),
    ['lead', 'busy'],
  )
  assert.equal(threadTreeOf(threads).attention.get('lead')?.id, 'grandchild')
  assert.deepEqual(
    descendantsOf('lead', threads).map((s) => s.id),
    ['child', 'grandchild'],
  )
})

test('a thread counts its descendants at work, grandchildren included', () => {
  const threads = [thread('lead', 'idle'), thread('a', 'working', 0, 'lead'), thread('b', 'idle', 0, 'lead'), thread('deep', 'working', 0, 'b'), thread('alone', 'working')]
  const working = threadTreeOf(threads).working
  assert.equal(working.get('lead'), 2)
  assert.equal(working.get('alone'), undefined)
})

const asking = (kind: Pending['kind']): Pending => ({ id: 'p/x', request: 'r', tool: 'Bash', summary: '', kind, input: {}, inputTooLarge: false, notes: [], reason: '' })

test('questionDescendant is the first descendant in the chat order that waits on a question', () => {
  const threads = [thread('lead', 'idle'), thread('a', 'waiting', 0, 'lead'), thread('b', 'waiting', 0, 'lead'), thread('c', 'waiting', 0, 'b'), thread('other', 'waiting')]
  const pending = { a: asking('tool'), b: asking('question'), c: asking('question'), other: asking('question') }
  assert.deepEqual(
    waitingDescendants('lead', threads, pending).map((s) => s.id),
    ['a', 'b', 'c'],
  )
  assert.equal(questionDescendant('lead', threads, pending)?.id, 'b')
  assert.equal(questionDescendant('lead', threads, { a: asking('plan') }), undefined)
})

test('a thread that waits needs the owner before its children', () => {
  const threads = [thread('lead', 'waiting'), thread('child', 'waiting', 0, 'lead')]
  assert.equal(threadTreeOf(threads).attention.get('lead')?.id, 'lead')
  assert.equal(threadTreeOf([thread('alone', 'idle')]).attention.get('alone'), undefined)
})

test('a thread needs the owner for its nearest waiting descendant', () => {
  const threads = [thread('lead', 'working'), thread('a', 'working', 0, 'lead'), thread('deep', 'waiting', 0, 'a'), thread('b', 'waiting', 0, 'lead')]
  assert.equal(threadTreeOf(threads).attention.get('lead')?.id, 'b')
})

test('rail counts a child in its parent\'s project', () => {
  const threads = [thread('lead', 'working'), { ...thread('child', 'waiting', 0, 'lead'), project: 'blog' }, { ...thread('own', 'waiting'), project: 'blog' }]
  assert.deepEqual(stateByProject(threads, 'waiting'), new Map([['shop', 1], ['blog', 1]]))
  assert.deepEqual(stateByProject(threads, 'working'), new Map([['shop', 1]]))
  assert.deepEqual(
    sidebarThreads(threads, 'blog').map((s) => s.id),
    ['own'],
  )
})

test('a project counts its top-level threads as the thread list groups them', () => {
  const threads = [
    thread('lead', 'working'),
    thread('child', 'waiting', 0, 'lead'),
    thread('asks', 'waiting'),
    thread('runs', 'working'),
    thread('helper', 'working', 0, 'runs'),
    thread('done', 'idle'),
    thread('asleep', 'settled'),
    { ...thread('elsewhere', 'working'), project: 'blog' },
  ]
  assert.deepEqual(projectCounts(threads, 'shop'), { waiting: 2, working: 1, idle: 1, settled: 1 })
  assert.deepEqual(projectCounts(threads, 'blog'), { waiting: 0, working: 1, idle: 0, settled: 0 })
  assert.deepEqual(projectCounts(threads, 'docs'), { waiting: 0, working: 0, idle: 0, settled: 0 })
})

test('a project counts a thread whose child works as working, as its light does', () => {
  const idle = [thread('lead', 'idle'), thread('child', 'working', 0, 'lead')]
  assert.deepEqual(projectCounts(idle, 'shop'), { waiting: 0, working: 1, idle: 0, settled: 0 })
  const asleep = [thread('lead', 'settled'), thread('child', 'idle', 0, 'lead'), thread('grandchild', 'working', 0, 'child')]
  assert.deepEqual(projectCounts(asleep, 'shop'), { waiting: 0, working: 1, idle: 0, settled: 0 })
  const asks = [thread('lead', 'idle'), thread('child', 'working', 0, 'lead'), thread('other', 'waiting', 0, 'lead')]
  assert.deepEqual(projectCounts(asks, 'shop'), { waiting: 1, working: 0, idle: 0, settled: 0 })
})

test('the next thread that needs the owner is the top thread of a waiting child', () => {
  const projects = [{ key: 'shop' }, { key: 'blog' }] as Project[]
  const threads = [thread('replied', 'idle'), thread('lead', 'working'), thread('child', 'waiting', 0, 'lead'), { ...thread('asks', 'waiting'), project: 'blog' }, thread('asleep', 'settled')]
  assert.deepEqual(
    urgentThreads(projects, threads).map((s) => s.id),
    ['lead', 'asks', 'replied'],
  )
})

test('the first thread opened is top-level, a lost child too', () => {
  const threads = [thread('child', 'working', 0, 'lead'), thread('lead', 'idle')]
  assert.equal(firstThread(threads, threadTreeOf(threads))?.id, 'lead')
  const lost = [thread('orphan', 'working', 0, 'deleted-lead'), thread('lead', 'idle')]
  assert.equal(firstThread(lost, threadTreeOf(lost))?.id, 'orphan')
})

test('the thread opened after a sleep is the next live top-level thread in sidebar order', () => {
  const threads = [thread('child', 'working', 0, 'lead'), thread('asleep', 'settled'), thread('lead', 'idle'), thread('busy', 'working'), thread('leaving', 'working')]
  assert.equal(nextThread(threads, 'shop', 'leaving')?.id, 'busy')
  assert.equal(nextThread([thread('leaving', 'idle'), thread('child', 'idle', 0, 'leaving')], 'shop', 'leaving'), undefined)
})

test('a kept clean-up says kept and why', () => {
  const s = { ...thread('a', 'settled'), cleanup: 'blocked' as const, cleanupReason: 'a shell is open in this worktree' }
  assert.equal(cleanupNote(s), 'Kept: a shell is open in this worktree')
})

test('side chats are kept apart from the threads', () => {
  const side = { ...thread('shop/side2345', 'working'), forkOf: 'shop/a', side: true }
  const rows = [thread('shop/a', 'idle'), side, thread('shop/b', 'waiting')]
  const { threads, sideChats } = splitSideChats(rows)
  assert.deepEqual(threads.map((s) => s.id), ['shop/a', 'shop/b'])
  assert.deepEqual(sideChats, [side])
})

test('a card shows work for a working thread with a start, and not for one that waits or has a waiting descendant', () => {
  const working = { ...thread('a', 'working'), workingSince: 5000 }
  assert.equal(workingSinceOf(working, undefined), 5000)
  assert.equal(workingSinceOf(working, thread('b', 'waiting')), null)
  assert.equal(workingSinceOf({ ...working, workingSince: 0 }, undefined), null)
  assert.equal(workingSinceOf({ ...thread('c', 'idle'), workingSince: 5000 }, undefined), null)
})
