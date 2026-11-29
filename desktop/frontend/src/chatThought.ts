// thoughtLine is the line a thinking block shows: its leading bold heading, else its first sentence, without markdown.
// While the block streams, the line grows until that sentence ends.
export function thoughtLine(text: string): string {
  const trimmed = text.trim()
  const heading = /^\*\*(.+?)\*\*/s.exec(trimmed)
  if (heading) return plain(heading[1])
  const end = /[.?!](?=\s)|。/.exec(trimmed)
  return plain(end ? trimmed.slice(0, end.index + 1) : trimmed)
}

// thoughtParagraph is the paragraph a thinking block shows, without markdown, and whether the block holds more. A
// leading paragraph that is only a bold heading heads the one after it.
export function thoughtParagraph(text: string): { text: string; more: boolean } {
  const paragraphs = paragraphsOf(text)
  const heading = /^\*\*(.+?)\*\*$/s.exec(paragraphs[0] ?? '')
  if (heading && paragraphs.length > 1) return { text: `${plain(heading[1])}: ${plain(paragraphs[1])}`, more: paragraphs.length > 2 }
  return { text: plain(paragraphs[0] ?? ''), more: paragraphs.length > 1 }
}

// thoughtParagraphs is every paragraph of a thinking block, without markdown, for the block opened.
export function thoughtParagraphs(text: string): string[] {
  return paragraphsOf(text).map(plain)
}

function paragraphsOf(text: string): string[] {
  return text
    .split(/\n\s*\n/)
    .map((p) => p.trim())
    .filter((p) => p !== '')
}

function plain(markdown: string): string {
  return markdown
    .replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/^#+\s+/, '')
    .replace(/\*+|`+|~~/g, '')
    .replace(/\s+/g, ' ')
    .trim()
}
