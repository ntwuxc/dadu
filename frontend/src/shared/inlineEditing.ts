import { sanitizeHTML } from './sanitize'

function escapeText(value: string): string {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
}

/** Convert pasted plain text into the same paragraph shape the editor writes. */
export function plainTextToHTML(value: string): string {
  const paragraphs = value.replace(/\r\n?/g, '\n').split(/\n{2,}/)
  return paragraphs
    .map((paragraph) => `<p>${paragraph.split('\n').map(escapeText).join('<br>')}</p>`)
    .join('')
}

/**
 * Normalize an editing surface before it becomes document data. Empty editor
 * markup is represented by one empty paragraph so a new block stays clickable.
 */
export function normalizeEditedHTML(value: string): string {
  const cleaned = sanitizeHTML(value).replace(/\u200B/g, '')
  if (!cleaned || /^(?:<br\s*\/?>|<p>\s*<br\s*\/?>\s*<\/p>)$/i.test(cleaned)) {
    return '<p></p>'
  }
  return cleaned
}

/** Accept a user-entered link only when it resolves to HTTP or HTTPS. */
export function safeWebURL(value: string): string | null {
  const trimmed = value.trim()
  if (!trimmed) return null
  const candidate = /^[a-z][a-z\d+.-]*:/i.test(trimmed) ? trimmed : `https://${trimmed}`
  try {
    const url = new URL(candidate)
    return url.protocol === 'http:' || url.protocol === 'https:' ? url.toString() : null
  } catch {
    return null
  }
}
