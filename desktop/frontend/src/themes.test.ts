import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import type { DarkTheme, LightTheme } from './types.ts'
import { cardTip, pickedModes, THEME_CARDS, themeHalves, withCard, type ThemeCardDef } from './themes.ts'

const card = (id: string) => THEME_CARDS.find((c) => c.id === id)!
const standard = { light: 'light', dark: 'black' } as const

const darkOnly: ThemeCardDef = { id: 'solo', label: 'Solo', previews: [{ mode: 'dark', theme: 'midnight' }] }

test('a theme with both appearances takes both halves, or the one picked by its circle', () => {
  assert.deepEqual(withCard(card('midnight'), standard), { light: 'midnight-light', dark: 'midnight' })
  assert.deepEqual(withCard(card('linen'), { light: 'light', dark: 'umber' }), { light: 'linen', dark: 'linen-dark' })
  assert.deepEqual(withCard(card('umber'), standard, 'light'), { light: 'umber-light', dark: 'black' })
  assert.deepEqual(withCard(card('upscope'), standard), { light: 'upscope-light', dark: 'upscope-dark' })
})

test('a theme with one appearance takes only that half', () => {
  assert.deepEqual(withCard(darkOnly, { light: 'linen', dark: 'black' }), { light: 'linen', dark: 'midnight' })
})

test('the default card takes both halves back, or the one picked by its circle', () => {
  const mixed = { light: 'linen', dark: 'umber' } as const
  assert.deepEqual(withCard(card('default'), mixed), standard)
  assert.deepEqual(withCard(card('default'), mixed, 'dark'), { light: 'linen', dark: 'black' })
  assert.deepEqual(withCard(card('default'), mixed, 'light'), { light: 'light', dark: 'umber' })
})

test('a card rings the appearances that show it', () => {
  const halves = { light: 'light', dark: 'midnight' } as const
  assert.deepEqual(pickedModes(card('default'), halves), ['light'])
  assert.deepEqual(pickedModes(card('midnight'), halves), ['dark'])
  assert.deepEqual(pickedModes(card('midnight'), { light: 'midnight-light', dark: 'midnight' }), ['light', 'dark'])
  assert.deepEqual(pickedModes(card('umber'), halves), [])
})

test('a saved theme this build does not have shows the default', () => {
  assert.deepEqual(themeHalves({ lightTheme: 'sepia' as LightTheme, darkTheme: 'violet' as DarkTheme }), standard)
  assert.deepEqual(themeHalves({ lightTheme: 'linen', darkTheme: 'umber' }), { light: 'linen', dark: 'umber' })
  assert.deepEqual(themeHalves({ lightTheme: 'umber-light', darkTheme: 'linen-dark' }), { light: 'umber-light', dark: 'linen-dark' })
  assert.deepEqual(themeHalves({ lightTheme: 'upscope-light', darkTheme: 'upscope-dark' }), { light: 'upscope-light', dark: 'upscope-dark' })
})

test('a card says which appearances it is for', () => {
  assert.equal(cardTip(card('default')), 'Use for both light and dark')
  assert.equal(cardTip(card('midnight')), 'Use for both light and dark')
  assert.equal(cardTip(darkOnly), 'Use for dark mode only')
  assert.equal(cardTip({ ...darkOnly, previews: [{ mode: 'light', theme: 'linen' }] }), 'Use for light mode only')
})

test('every theme in the library has its colours in tokens.css', () => {
  const css = readFileSync(new URL('./tokens.css', import.meta.url), 'utf8')
  for (const { previews } of THEME_CARDS) for (const { theme } of previews) assert.equal(css.includes(`[data-preview='${theme}']`), true, theme)
})

test('every theme block defines the chat look tokens', () => {
  const css = readFileSync(new URL('./tokens.css', import.meta.url), 'utf8')
  const blocks = css.split(/^(?=:root[,\[])/m).filter((b) => b.includes('color-scheme:'))
  assert.equal(blocks.length, 10)
  for (const block of blocks) for (const token of ['--link', '--chip-ink', '--code-bg', '--bg-user-message', '--agent-claude', '--agent-codex']) assert.equal(new RegExp(`^\\s*${token}:`, 'm').test(block), true, `${block.split('{')[0].trim()} ${token}`)
})
