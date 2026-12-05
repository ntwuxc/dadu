import { describe, expect, it } from 'vitest'
import { applyCodeChanges, diffText } from './codeChanges'

describe('codeChanges', () => {
  it('produces an insert change', () => {
    expect(diffText('print(1)', 'print(12)')).toEqual([{ from: 7, to: 7, insert: '2' }])
  })

  it('produces a delete change', () => {
    expect(diffText('print(12)', 'print(1)')).toEqual([{ from: 7, to: 8, insert: '' }])
  })

  it('produces a replace change', () => {
    expect(diffText('print(1)', 'print(2)')).toEqual([{ from: 6, to: 7, insert: '2' }])
  })

  it('returns no change for equal text', () => {
    expect(diffText('abc', 'abc')).toEqual([])
  })

  it('applies changes to the current text without replacing unrelated content', () => {
    const teacherBase = 'print(777)'
    const studentText = 'print(888)'
    const changes = diffText(teacherBase, 'print(777) # demo')
    expect(applyCodeChanges(studentText, changes)).toBe('print(888) # demo')
  })

  it('applies a batch of non-overlapping changes from high offset down', () => {
    const changes = [
      { from: 0, to: 1, insert: 'A' },
      { from: 4, to: 5, insert: 'B' },
    ]
    expect(applyCodeChanges('012345', changes)).toBe('A123B5')
  })

  it('handles UTF-16 surrogate pairs', () => {
    const oldText = "print('😀')"
    const newText = "print('😃')"
    const changes = diffText(oldText, newText)
    expect(applyCodeChanges(oldText, changes)).toBe(newText)
    expect(changes[0].from).toBe(7)
    expect(changes[0].to).toBe(9)
  })
})
