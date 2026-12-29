import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { ToolCall } from './chatTimeline.ts'
import { callsLabel, callsState, formatWorked, resultLines, toolBody, toolSummary } from './chatTools.ts'

const folder = '/work/shop'

test('Bash shows its description and the first line of the command', () => {
  const s = toolSummary('Bash', { command: 'npm test\nnpm run build', description: 'Run the tests' }, folder)
  assert.deepEqual([s.title, s.detail], ['Run the tests', 'npm test'])
  assert.equal(toolSummary('Bash', { command: 'ls' }, folder).title, 'Run')
})

test('Read shows its path', () => {
  const s = toolSummary('Read', { file_path: '/work/shop/src/a.ts' }, folder)
  assert.deepEqual([s.title, s.detail], ['Read', 'src/a.ts'])
})

test('Edit, MultiEdit and Write count their lines', () => {
  const edit = toolSummary('Edit', { file_path: '/work/shop/a.ts', old_string: 'a\nb', new_string: 'c\nd\ne' }, folder)
  assert.deepEqual([edit.title, edit.detail], ['Edit', 'a.ts +3 −2'])
  const multi = toolSummary('MultiEdit', { file_path: '/work/shop/a.ts', edits: [{ old_string: 'a', new_string: 'b' }, { old_string: 'c', new_string: '' }] }, folder)
  assert.equal(multi.detail, 'a.ts +1 −2')
  const write = toolSummary('Write', { file_path: '/work/shop/a.ts', content: 'x\ny\nz' }, folder)
  assert.deepEqual([write.title, write.detail], ['Write', 'a.ts +3 −0'])
})

test('a line break at the end of a text is no line of its own', () => {
  const detail = (tool: string, input: object) => toolSummary(tool, { file_path: 'a', ...input }, folder).detail
  assert.equal(detail('Write', { content: 'green\n' }), 'a +1 −0')
  assert.equal(detail('Edit', { old_string: 'x\n', new_string: 'y\nz\n' }), 'a +2 −1')
  assert.equal(detail('Edit', { old_string: '', new_string: '\n' }), 'a +1 −0')
  assert.equal(detail('Write', { content: 'x\n\n' }), 'a +2 −0')
  assert.deepEqual(toolBody('Edit', { file_path: 'a', old_string: 'x\n', new_string: 'y\n' }), { diff: [{ sign: '−', text: 'x' }, { sign: '+', text: 'y' }] })
})

test('an Edit that replaces every match says so', () => {
  assert.equal(toolSummary('Edit', { file_path: 'a.ts', old_string: 'a', new_string: 'b', replace_all: true }, folder).detail, 'a.ts +1 −1 · all')
})

test('Grep and Glob show the pattern', () => {
  assert.deepEqual(toolSummary('Grep', { pattern: 'foo.*' }, folder), { icon: 'search', title: 'Grep', detail: 'foo.*' })
  assert.equal(toolSummary('Glob', { pattern: '**/*.ts' }, folder).detail, '**/*.ts')
})

test('WebFetch shows the URL and WebSearch the query', () => {
  assert.equal(toolSummary('WebFetch', { url: 'https://example.com' }, folder).detail, 'https://example.com')
  assert.equal(toolSummary('WebSearch', { query: 'go slog' }, folder).detail, 'go slog')
})

test('Task and Agent show their description', () => {
  assert.equal(toolSummary('Task', { description: 'Find the router' }, folder).detail, 'Find the router')
  assert.equal(toolSummary('Agent', { description: 'Review' }, folder).detail, 'Review')
})

test('TodoWrite shows how many tasks', () => {
  assert.equal(toolSummary('TodoWrite', { todos: [{}, {}, {}] }, folder).detail, '3 tasks')
  assert.equal(toolSummary('TodoWrite', { todos: [{}] }, folder).detail, '1 task')
})

test('an MCP tool shows its server and name', () => {
  const s = toolSummary('mcp__github__create_issue', { title: 'x' }, folder)
  assert.deepEqual([s.title, s.detail], ['github · create_issue', ''])
})

test('any other tool shows its input as JSON, clipped to 120 characters', () => {
  assert.equal(toolSummary('Weird', { a: 1 }, folder).detail, '{"a":1}')
  const long = toolSummary('Weird', { text: 'x'.repeat(300) }, folder).detail
  assert.equal(long.length, 120)
  assert.equal(long.endsWith('…'), true)
})

test('a missing or odd input does not throw', () => {
  assert.equal(toolSummary('Read', null, folder).detail, '')
  assert.equal(toolSummary('Bash', 'text', folder).title, 'Run')
})

test('paths are shown relative to the thread folder', () => {
  assert.equal(toolSummary('Read', { file_path: '/work/shop/a/b.ts' }, folder).detail, 'a/b.ts')
  assert.equal(toolSummary('Read', { file_path: '/work/shop/a/b.ts' }, '/work/shop/').detail, 'a/b.ts')
  assert.equal(toolSummary('Read', { file_path: '/work/shop-other/b.ts' }, folder).detail, '/work/shop-other/b.ts')
  assert.equal(toolSummary('Read', { file_path: '/etc/hosts' }, folder).detail, '/etc/hosts')
  assert.equal(toolSummary('Read', { file_path: '/etc/hosts' }, '').detail, '/etc/hosts')
})

test('formatWorked', () => {
  assert.equal(formatWorked(4000), '4s')
  assert.equal(formatWorked(59_999), '59s')
  assert.equal(formatWorked(60_000), '1m')
  assert.equal(formatWorked(134_000), '2m 14s')
  assert.equal(formatWorked(3_780_000), '1h 3m')
  assert.equal(formatWorked(3_723_000), '1h 2m 3s')
  assert.equal(formatWorked(3_603_000), '1h 3s')
  assert.equal(formatWorked(3_600_000), '1h')
  assert.equal(formatWorked(-5), '0s')
  assert.equal(formatWorked(420), '0s')
})

test('a finished turn\'s time is precise below ten seconds', () => {
  assert.deepEqual([420, 6_340, 9_990, 10_000, 42_500, 63_000].map((ms) => formatWorked(ms, true)), ['420ms', '6.3s', '9.9s', '10s', '42s', '1m 3s'])
})

test('an Edit opens as a diff and a Bash as its full command', () => {
  assert.deepEqual(toolBody('Edit', { file_path: 'a', old_string: 'x\ny', new_string: 'z' }), {
    diff: [
      { sign: '−', text: 'x' },
      { sign: '−', text: 'y' },
      { sign: '+', text: 'z' },
    ],
  })
  assert.deepEqual(toolBody('Bash', { command: 'a\nb' }), { text: 'a\nb' })
  assert.deepEqual(toolBody('Write', { file_path: 'a', content: 'q' }), { diff: [{ sign: '+', text: 'q' }] })
  assert.deepEqual(toolBody('Grep', { pattern: 'p' }), { text: '{\n  "pattern": "p"\n}' })
})

test('the edits of a MultiEdit are told apart', () => {
  const body = toolBody('MultiEdit', { file_path: 'a', edits: [{ old_string: 'a', new_string: 'b' }, { old_string: 'c', new_string: 'd' }] })
  assert.deepEqual(body, {
    diff: [
      { sign: '−', text: 'a' },
      { sign: '+', text: 'b' },
      { sign: ' ', text: '…' },
      { sign: '−', text: 'c' },
      { sign: '+', text: 'd' },
    ],
  })
})

test('each file of an edit of several is named once', () => {
  const edits = [{ file_path: 'a', old_string: 'x', new_string: '' }, { file_path: 'a', old_string: 'y', new_string: '' }, { file_path: 'b → c', old_string: '', new_string: '' }, { file_path: 'd', old_string: '', new_string: 'z' }]
  assert.deepEqual(toolBody('MultiEdit', { file_path: 'a, b → c, d', edits }), {
    diff: [
      { sign: ' ', text: 'a' },
      { sign: '−', text: 'x' },
      { sign: ' ', text: '…' },
      { sign: '−', text: 'y' },
      { sign: ' ', text: 'b → c' },
      { sign: ' ', text: 'd' },
      { sign: '+', text: 'z' },
    ],
  })
})

test('a result shows its first 20 lines until all are asked for', () => {
  const text = Array.from({ length: 25 }, (_, i) => `l${i + 1}`).join('\n')
  const clipped = resultLines(text, false)
  assert.equal(clipped.total, 25)
  assert.equal(clipped.shown.split('\n').length, 20)
  assert.equal(resultLines(text, true).shown, text)
  assert.equal(resultLines('one', false).total, 1)
})

const call = (tool: string, input: unknown, more: Partial<ToolCall> = {}): ToolCall => ({ id: `${tool}-${JSON.stringify(input)}`, tool, input, result: '', error: false, ...more })

test('one call names itself', () => {
  assert.equal(callsLabel([call('Bash', { description: 'Find the config file', command: 'grep -n x' })], '/w'), 'Find the config file')
  assert.equal(callsLabel([call('Bash', { command: 'ls -la\npwd' })], '/w'), 'ls -la')
  assert.equal(callsLabel([call('Bash', {})], '/w'), 'Run')
  assert.equal(callsLabel([call('Read', { file_path: '/w/src/a.ts' })], '/w'), 'Read src/a.ts')
  assert.equal(callsLabel([call('Edit', { file_path: '/w/b.ts', old_string: 'a', new_string: 'b' })], '/w'), 'Edit b.ts +1 −1')
})

test('several calls are counted by kind, in order', () => {
  const calls = [
    call('Bash', { command: 'ls' }),
    call('Read', { file_path: '/w/a.ts' }),
    call('Bash', { command: 'pwd' }),
    call('Edit', { file_path: '/w/a.ts', old_string: 'a', new_string: 'b' }),
    call('Edit', { file_path: '/w/a.ts', old_string: 'c', new_string: 'd' }),
    call('Grep', { pattern: 'x' }),
  ]
  assert.equal(callsLabel(calls, '/w'), 'Ran 2 commands · Read 1 file · Edited 1 file · Searched 1 time')
})

test('other tools are counted together', () => {
  assert.equal(callsLabel([call('mcp__x__y', { a: 1 }), call('mcp__x__y', { a: 2 }), call('Bash', { command: 'ls' })], '/w'), '2 other calls · Ran 1 command')
  assert.equal(callsLabel([call('mcp__x__y', { a: 1 }), call('Read', { file_path: '/w/a.ts' })], '/w'), '1 other call · Read 1 file')
})

test('the line is red when a call failed or was denied', () => {
  const ok = call('Bash', { command: 'ls' })
  assert.equal(callsState([ok, call('Bash', { command: 'x' }, { error: true })], false).failed, true)
  assert.equal(callsState([ok, call('Bash', { command: 'y' }, { answer: 'deny' })], false).failed, true)
  assert.equal(callsState([ok], false).failed, false)
})

test('the line spins only while the turn runs', () => {
  const waiting = call('Bash', { command: 'sleep 9' }, { result: null })
  assert.equal(callsState([waiting], true).running, true)
  assert.equal(callsState([waiting], false).running, false)
  assert.equal(callsState([call('Bash', { command: 'ls' })], true).running, false)
})
