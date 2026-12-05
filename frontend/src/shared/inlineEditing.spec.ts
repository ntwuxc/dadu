import { describe, expect, it } from 'vitest'
import { normalizeEditedHTML, plainTextToHTML, safeWebURL } from './inlineEditing'

describe('inline editing helpers', () => {
  it('turns pasted plain text into paragraphs without interpreting markup', () => {
    expect(plainTextToHTML('a < b\nnext\n\n<script>')).toBe(
      '<p>a &lt; b<br>next</p><p>&lt;script&gt;</p>',
    )
  })

  it('normalizes empty editor markup', () => {
    expect(normalizeEditedHTML('<p><br></p>')).toBe('<p></p>')
    expect(normalizeEditedHTML('<p>hello</p>')).toBe('<p>hello</p>')
  })

  it('only accepts web links', () => {
    expect(safeWebURL('example.com')).toBe('https://example.com/')
    expect(safeWebURL('javascript:alert(1)')).toBeNull()
    expect(safeWebURL('file:///tmp/a')).toBeNull()
  })
})
