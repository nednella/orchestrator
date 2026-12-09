import remarkGfm from 'remark-gfm'
import type { Options } from 'react-markdown'

export const WEB_LINK = /^(https?:|mailto:)/i

export const markdownProps: Options = {
  remarkPlugins: [remarkGfm],
  skipHtml: true,
  urlTransform: (url) => (WEB_LINK.test(url) ? url : ''),
  disallowedElements: ['img'],
  unwrapDisallowed: true,
}

type MarkdownNode = { type: string; value?: string; children?: MarkdownNode[] }

const FLOW = new Set(['root', 'blockquote', 'listItem'])

const typedLines = (text: string) => text.split(/\r?\n/).flatMap((value, i): MarkdownNode[] => [...(i > 0 ? [{ type: 'break' }] : []), ...(value ? [{ type: 'text', value }] : [])])

function asTyped(node: MarkdownNode) {
  if (!node.children) return
  node.children = node.children.flatMap((child): MarkdownNode[] => {
    if (child.type === 'html' && FLOW.has(node.type)) return [{ type: 'paragraph', children: typedLines(child.value ?? '') }]
    if (child.type === 'text' || child.type === 'html') return typedLines(child.value ?? '')
    asTyped(child)
    return [child]
  })
}

// The composer sends a new line as one newline, which markdown would join into the line before, and does not escape
// `<`, so a tag the owner typed would be dropped as HTML. Typed text keeps both as they were typed.
export const typedMarkdownProps: Options = { ...markdownProps, remarkPlugins: [remarkGfm, () => asTyped] }

export function codeLanguage(className?: string): string {
  return /(?:^|\s)language-(\S+)/.exec(className ?? '')?.[1] ?? ''
}

// textCache keeps values by the text they were made from, the least recently used going first once the texts come to
// more than limit characters in all. A text over a quarter of the limit is never kept.
export function textCache<V>(limit: number) {
  const entries = new Map<string, V>()
  let size = 0
  return {
    get(text: string): V | undefined {
      const value = entries.get(text)
      if (value === undefined) return undefined
      entries.delete(text)
      entries.set(text, value)
      return value
    },
    set(text: string, value: V) {
      if (text.length > limit / 4 || entries.has(text)) return
      entries.set(text, value)
      size += text.length
      for (const old of entries.keys()) {
        if (size <= limit) break
        entries.delete(old)
        size -= old.length
      }
    },
  }
}

// lastLine is the number of the last line of a block's text, the line a block being written is still writing.
export const lastLine = (text: string) => text.trimEnd().split('\n').length

// settled says a link or code span that ends at line end is whole: the block it is in is not being written, writing 0,
// or it is above the line being written, which closes an open code span and so makes a path of every prefix.
export const settled = (writing: number, end: number | undefined) => writing === 0 || (end !== undefined && end < writing)
