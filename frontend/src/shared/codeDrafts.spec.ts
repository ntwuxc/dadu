import { beforeEach, describe, expect, it, vi } from 'vitest'
import { loadPractice, rebasePractice, savePractice } from './codeDrafts'

describe('student practice storage', () => {
  beforeEach(() => localStorage.clear())

  it('restores practice by lesson and block without depending on the publication revision', () => {
    expect(savePractice('lesson-a', { block: '# note\nprint(1)', empty: '' })).toBe(true)
    expect(savePractice('lesson-b', { block: 'print(2)' })).toBe(true)
    expect(loadPractice('lesson-a')).toEqual({ block: '# note\nprint(1)', empty: '' })
    expect(loadPractice('lesson-b')).toEqual({ block: 'print(2)' })
    expect(loadPractice('missing')).toEqual({})
  })

  it('ignores malformed saved data while keeping valid code entries', () => {
    localStorage.setItem('dadu:practice:bad', '{')
    localStorage.setItem('dadu:practice:partial', JSON.stringify({ ok: 'print(1)', bad: 42 }))
    expect(loadPractice('bad')).toEqual({})
    expect(loadPractice('partial')).toEqual({ ok: 'print(1)' })
  })

  it('reports an unavailable browser store so practice can still be exported', () => {
    const write = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new DOMException('Storage is full', 'QuotaExceededError')
    })
    try {
      expect(savePractice('lesson-a', { block: '' })).toBe(false)
    } finally {
      write.mockRestore()
    }
  })

  it('saves the teacher baseline with the visible code for the next connection', () => {
    const block = { baseline: 'print(1)', code: 'print(2)' }
    expect(savePractice('lesson', { block })).toBe(true)
    expect(loadPractice('lesson')).toEqual({ block })
  })
})

describe('rebasePractice', () => {
  it('maps a live change past a student insertion using UTF-16 offsets', () => {
    const practice = { baseline: 'print("😀", 1)', code: '# note\nprint("😀", 1)' }
    const updated = rebasePractice(practice, 'print("😀", 20)', [{ from: 12, to: 13, insert: '20' }])
    expect(updated.code).toBe('# note\nprint("😀", 20)')
  })

  it('keeps the student replacement and applies the other teacher changes', () => {
    const practice = { baseline: 'print(1)\nprint(2)', code: 'print(8)\nprint(2)' }
    const updated = rebasePractice(practice, 'print(7)\nprint(3)', [
      { from: 6, to: 7, insert: '7' },
      { from: 15, to: 16, insert: '3' },
    ])
    expect(updated.code).toBe('print(8)\nprint(3)')
  })

  it('deduplicates the same append and brings in different writes at the same position', () => {
    const practice = { baseline: 'x = 1', code: 'x = 1\nprint(x)' }
    expect(rebasePractice(practice, practice.code).code).toBe(practice.code)
    expect(rebasePractice(practice, 'x = 1\nx += 1').code).toBe('x = 1\nx += 1\nprint(x)')
  })

  it('merges separate snapshot changes after reconnecting', () => {
    const practice = { baseline: 'x = 1\nprint(x)\ny = 2', code: 'x = 1\nprint(x * 10)\ny = 2' }
    expect(rebasePractice(practice, 'x = 3\nprint(x)\ny = 4').code).toBe('x = 3\nprint(x * 10)\ny = 4')
  })
})
