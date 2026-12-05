import { describe, expect, it } from 'vitest'
import { renderBlock, renderDocument } from './renderer'
import type { LessonDocument } from './model'

describe('renderer', () => {
  it('strips dangerous HTML from text blocks', () => {
    const html = renderBlock({ id: 'b1', kind: 'text', html: '<p onclick="alert(1)">hi<script>alert(2)</script></p>' })
    expect(html).not.toContain('<script')
    expect(html).not.toContain('onclick')
    expect(html).toContain('hi')
  })

  it('renders unknown blocks as a degraded placeholder', () => {
    const html = renderBlock({ id: 'b2', kind: 'futurekind', futureField: 'x' })
    expect(html).toContain('未知块类型')
    expect(html).toContain('futurekind')
  })

  it('escapes code block content', () => {
    const html = renderBlock({ id: 'b3', kind: 'code', language: 'python', code: '<script>alert(1)</script>' })
    expect(html).not.toContain('<script>')
    expect(html).toContain('&lt;script&gt;')
  })

  it('renders a full document without failing on mixed blocks', () => {
    const doc: LessonDocument = {
      formatVersion: 1,
      title: '课',
      sections: [{
        id: 's1',
        title: '标题',
        blocks: [
          { id: 'b1', kind: 'text', html: '<p>ok</p>' },
          { id: 'b2', kind: 'table', rows: [['a', 'b']] },
          { id: 'b3', kind: 'weird' },
        ],
      }],
    }
    const html = renderDocument(doc)
    expect(html).toContain('block-text')
    expect(html).toContain('block-table')
    expect(html).toContain('block-unknown')
  })
})
