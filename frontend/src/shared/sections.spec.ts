import { describe, expect, it } from 'vitest'
import { clampIndex, reorderSections, sectionPreview } from './sections'
import type { Section } from './model'

function section(id: string, title: string, blocks: Section['blocks'] = []): Section {
  return { id, title, blocks }
}

describe('sections', () => {
  it('moves a section down and up', () => {
    const input = [section('a', 'A'), section('b', 'B'), section('c', 'C')]
    expect(reorderSections(input, 0, 2).map((s) => s.id)).toEqual(['b', 'c', 'a'])
    expect(reorderSections(input, 2, 0).map((s) => s.id)).toEqual(['c', 'a', 'b'])
  })

  it('leaves order unchanged for invalid indexes', () => {
    const input = [section('a', 'A'), section('b', 'B')]
    expect(reorderSections(input, 0, 0).map((s) => s.id)).toEqual(['a', 'b'])
    expect(reorderSections(input, -1, 1).map((s) => s.id)).toEqual(['a', 'b'])
    expect(reorderSections(input, 1, 9).map((s) => s.id)).toEqual(['a', 'b'])
  })

  it('clamps the active index', () => {
    expect(clampIndex(-3, 4)).toBe(0)
    expect(clampIndex(2, 4)).toBe(2)
    expect(clampIndex(9, 4)).toBe(3)
    expect(clampIndex(0, 0)).toBe(0)
  })

  it('builds a plain-text thumbnail preview from mixed blocks', () => {
    const preview = sectionPreview(
      section('a', 'A', [
        { id: 'b1', kind: 'text', html: '<h2>标题</h2><p>正文 <strong>重点</strong></p>' },
        { id: 'b2', kind: 'code', language: 'python', code: 'print(1)\nprint(2)' },
        { id: 'b3', kind: 'table', rows: [['甲', '乙']] },
      ]),
    )
    expect(preview).toContain('标题')
    expect(preview).toContain('正文')
    expect(preview).toContain('print(1)')
    expect(preview).toContain('甲 乙')
    expect(preview).not.toContain('<')
  })

  it('truncates long previews', () => {
    const preview = sectionPreview(section('a', 'A', [{ id: 'b', kind: 'text', html: 'x'.repeat(200) }]), 20)
    expect(preview.length).toBe(21)
    expect(preview.endsWith('…')).toBe(true)
  })
})
