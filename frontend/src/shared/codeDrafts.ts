import { ChangeSet, Text } from '@codemirror/state'
import { diffCode, type CodeChange } from './codeChanges'

export interface Practice {
  baseline: string
  code: string
}

export type DraftMap = Record<string, Practice | string>

export function normalizeCode(code: string): string {
  return code.replace(/\r\n?/g, '\n')
}

export function rebasePractice(practice: Practice, baseline: string, changes?: CodeChange[]): Practice {
  if (practice.baseline === baseline) return practice
  const local = diffCode(practice.baseline, practice.code)
  const incoming = (changes ?? diffCode(practice.baseline, baseline)).map((change) => {
    const conflicts = local.some((edit) => {
      // Prefer student replacements inside a range both sides changed. Keep
      // insertions at either end of a local edit and deduplicate equal inserts.
      const overlaps = change.from < edit.to && edit.from < change.to && edit.from < edit.to
      const sameInsertion = change.from === change.to && edit.from === edit.to &&
        change.from === edit.from && change.insert === edit.insert
      return overlaps || sameInsertion
    })
    return conflicts ? { ...change, insert: '' } : change
  })
  const localChanges = ChangeSet.of(local, practice.baseline.length)
  const teacherChanges = ChangeSet.of(incoming, practice.baseline.length)
  const code = teacherChanges.map(localChanges, true).apply(Text.of(practice.code.split('\n'))).toString()
  return { baseline, code }
}

function storageKey(lessonId: string): string {
  return `dadu:practice:${lessonId}`
}

export function loadPractice(lessonId: string): DraftMap {
  try {
    const saved: unknown = JSON.parse(localStorage.getItem(storageKey(lessonId)) ?? '{}')
    if (!saved || typeof saved !== 'object' || Array.isArray(saved)) return {}
    return Object.fromEntries(Object.entries(saved).filter((entry): entry is [string, Practice | string] => {
      const [, value] = entry
      return typeof value === 'string' || (value !== null && typeof value === 'object' &&
        typeof value.baseline === 'string' && typeof value.code === 'string')
    }))
  } catch {
    return {}
  }
}

export function savePractice(lessonId: string, drafts: DraftMap): boolean {
  try {
    localStorage.setItem(storageKey(lessonId), JSON.stringify(drafts))
    return true
  } catch {
    return false
  }
}
