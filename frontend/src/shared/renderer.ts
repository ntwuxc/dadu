import { sanitizeHTML, sanitizeInline } from './sanitize'
import type { Block, LessonDocument, Section } from './model'

function escapeHTML(text: string): string {
  return text
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
}

export function renderBlock(block: Block): string {
  switch (block.kind) {
    case 'text':
      return `<div class="block block-text">${sanitizeHTML(block.html ?? '')}</div>`
    case 'image': {
      const src = `/api/assets/${encodeURIComponent(block.assetId ?? '')}`
      const alt = escapeHTML(block.alt ?? '')
      const caption = sanitizeInline(block.caption ?? '')
      const fig = caption ? `<figcaption>${caption}</figcaption>` : ''
      return `<figure class="block block-image"><img src="${src}" alt="${alt}" loading="lazy">${fig}</figure>`
    }
    case 'table': {
      const rows = (block.rows ?? []).map((row) => {
        const cells = row.map((cell) => `<td>${sanitizeInline(cell)}</td>`).join('')
        return `<tr>${cells}</tr>`
      }).join('')
      return `<div class="block block-table"><table><tbody>${rows}</tbody></table></div>`
    }
    case 'code': {
      const language = escapeHTML(block.language ?? '')
      return `<div class="block block-code"><pre><code class="language-${language}">${escapeHTML(block.code ?? '')}</code></pre></div>`
    }
    default:
      return `<div class="block block-unknown" data-kind="${escapeHTML(block.kind)}">未知块类型：${escapeHTML(block.kind)}</div>`
  }
}

export function renderSection(section: Section): string {
  const title = section.title
    ? `<h2 class="section-title">${sanitizeInline(section.title)}</h2>`
    : ''
  return `<section class="section" data-id="${escapeHTML(section.id)}">${title}${section.blocks.map(renderBlock).join('')}</section>`
}

export function renderDocument(doc: LessonDocument): string {
  return doc.sections.map(renderSection).join('')
}
