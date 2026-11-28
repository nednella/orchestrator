import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { imagePath, isWidePreview, previewCSP, previewDialogFrameStyle, previewDocument, previewFrame, previewParts, previewTokens } from './questionPreview.ts'

test('plain text is a code block, markdown is markdown', () => {
  assert.deepEqual(previewParts('+------+\n| Cart |\n+------+'), [{ kind: 'code', text: '+------+\n| Cart |\n+------+' }])
  assert.deepEqual(previewParts('- a\n- b'), [{ kind: 'code', text: '- a\n- b' }], 'a dash alone may be a mockup')
  assert.deepEqual(previewParts('## Stepper\n\nThree **routes**'), [{ kind: 'markdown', text: '## Stepper\n\nThree **routes**' }])
  assert.deepEqual(previewParts('```ts\nconst a = 1\n```'), [{ kind: 'markdown', text: '```ts\nconst a = 1\n```' }])
  assert.deepEqual(previewParts(''), [])
  assert.deepEqual(previewParts('  \n\n'), [])
})

test('images and html blocks come out in order', () => {
  const parts = previewParts('Before\n\n![Stepper](/tmp/a.png)\n\n```html\n<b>hi</b>\n```\n\n![](shots/b.png "title")')
  assert.deepEqual(parts, [
    { kind: 'code', text: 'Before' },
    { kind: 'image', alt: 'Stepper', src: '/tmp/a.png' },
    { kind: 'html', html: '<b>hi</b>' },
    { kind: 'image', alt: '', src: 'shots/b.png' },
  ])
})

test('a preview that is a whole html fragment with no fence is a page', () => {
  const page = '<div style="padding:24px"><b>Counts</b></div>'
  assert.deepEqual(previewParts(page), [{ kind: 'html', html: page }])
  assert.deepEqual(previewParts(`\n  ${page}\n`), [{ kind: 'html', html: page }])
  assert.deepEqual(previewParts('<!doctype html><p>x</p>'), [{ kind: 'html', html: '<!doctype html><p>x</p>' }])
  assert.deepEqual(previewParts('<!DOCTYPE html><p>x</p>'), [{ kind: 'html', html: '<!DOCTYPE html><p>x</p>' }])
  assert.deepEqual(previewParts('<Checkout>\n  <Address />\n</Checkout>'), [{ kind: 'code', text: '<Checkout>\n  <Address />\n</Checkout>' }], 'a component is code')
  assert.deepEqual(previewParts('<- back | next ->'), [{ kind: 'code', text: '<- back | next ->' }], 'an arrow is a mockup')
  assert.deepEqual(previewParts('<b>bold</b> then text'), [{ kind: 'code', text: '<b>bold</b> then text' }], 'text after a tag is no page')
})

test('a preview that is only an image or a page takes a whole row, and so does a wide line', () => {
  assert.equal(isWidePreview(previewParts('![a](/tmp/a.png)')), true)
  assert.equal(isWidePreview(previewParts('```html\n<p>x</p>\n```')), true)
  assert.equal(isWidePreview(previewParts('/checkout/address\n/checkout/payment')), false)
  assert.equal(isWidePreview(previewParts('x'.repeat(60))), true)
  assert.equal(isWidePreview([]), false)
})

test('an image is a path, never an address', () => {
  assert.equal(imagePath('/tmp/a.png'), '/tmp/a.png')
  assert.equal(imagePath('shots/a.png'), 'shots/a.png')
  assert.equal(imagePath('file:///tmp/a%20b.png'), '/tmp/a b.png')
  for (const src of ['https://example.com/a.png', 'http://x/a.png', 'data:image/png;base64,AAAA', 'javascript:alert(1)', 'ftp://x/a.png']) assert.equal(imagePath(src), null, src)
})

test('the page of an html block carries the policy first and the theme tokens, and the sandbox is empty', () => {
  const values = { 'color-scheme': 'dark', '--bg-app': '#000', '--text': '#f5f5f5', '--accent': 'oklch(0.571 0.21 264)', '--danger': '</style><script>x</script>', '--ignored': '1' }
  const { srcDoc, sandbox } = previewFrame('<h1 style="color:var(--accent)">Hi</h1>', values)
  assert.equal(sandbox, '')
  assert.equal(srcDoc.startsWith(`<meta http-equiv="Content-Security-Policy" content="${previewCSP}">`), true, srcDoc)
  assert.equal(previewCSP, "default-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:")
  assert.equal(srcDoc.includes(':root{color-scheme:dark;--bg-app:#000;--text:#f5f5f5;--accent:oklch(0.571 0.21 264)}a,area{pointer-events:none}'), true, srcDoc)
  assert.equal(!srcDoc.includes('--ignored') && !srcDoc.includes('<script'), true, 'a value that would end the rule is left out')
  assert.equal(srcDoc.endsWith('<h1 style="color:var(--accent)">Hi</h1>'), true)
  assert.equal(previewDocument('', {}), `<meta http-equiv="Content-Security-Policy" content="${previewCSP}"><base target="_blank"><style>:root{}a,area{pointer-events:none}</style>`)
})

test('the full-size frame takes the pointer so that it scrolls, and its links open nowhere', () => {
  assert.equal('pointerEvents' in previewDialogFrameStyle, false)
  const { srcDoc, sandbox } = previewFrame('<a href="https://example.com">x</a>', {})
  assert.equal(sandbox, '', 'no allow-popups, so a link that targets a new window is refused')
  assert.equal(srcDoc.includes('<base target="_blank">') && srcDoc.includes('a,area{pointer-events:none}'), true, srcDoc)
})

test('the prompt names every token a page may use', () => {
  const prompt = readFileSync(new URL('../../../internal/prompts/base.md', import.meta.url), 'utf8')
  for (const name of previewTokens) assert.equal(prompt.includes(`\`${name}\``), true, `base.md does not name ${name}`)
})
