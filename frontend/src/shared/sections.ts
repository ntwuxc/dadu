import type { Section } from './model'

// reorderSections returns a new array with the item at `from` moved to `to`.
// Invalid indexes leave the order unchanged.
export function reorderSections(sections: Section[], from: number, to: number): Section[] {
  if (from === to || from < 0 || to < 0 || from >= sections.length || to >= sections.length) {
    return sections.slice()
  }
  const next = sections.slice()
  const [moved] = next.splice(from, 1)
  next.splice(to, 0, moved)
  return next
}

export function clampIndex(index: number, length: number): number {
  if (length <= 0) return 0
  if (index < 0) return 0
  if (index >= length) return length - 1
  return index
}

function stripHTML(html: string): string {
  return html
    .replace(/<[^>]*>/g, ' ')
    .replace(/&nbsp;/g, ' ')
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&amp;/g, '&')
    .replace(/\s+/g, ' ')
    .trim()
}

// sectionPreview produces the short plain-text summary shown in the right-hand
// section thumbnails.
export function sectionPreview(section: Section, maxChars = 120): string {
  const parts: string[] = []
  for (const block of section.blocks) {
    switch (block.kind) {
      case 'text':
        parts.push(stripHTML(block.html ?? ''))
        break
      case 'code':
        parts.push((block.code ?? '').split('\n')[0] ?? '')
        break
      case 'table':
        parts.push((block.rows ?? []).flat().join(' '))
        break
      case 'image':
        parts.push(block.caption || block.alt || '图片')
        break
      default:
        parts.push(String(block.kind))
    }
  }
  const text = parts.join(' ').replace(/\s+/g, ' ').trim()
  return text.length > maxChars ? `${text.slice(0, maxChars)}…` : text
}
