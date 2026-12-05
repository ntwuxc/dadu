import { ChangeSet } from '@codemirror/state'
import { diffCode } from './codeChanges'

export interface CodePresence {
  pointer: { pos: number; dx: number; dy: number; click?: number } | null
  selection: { anchor: number; head: number } | null
}

export function codePresenceMapping(baseline: string, code: string): ChangeSet {
  return ChangeSet.of(diffCode(baseline, code), baseline.length)
}

export function mapCodePresence(presence: CodePresence, mapping: ChangeSet): CodePresence {
  const { pointer, selection } = presence
  const { anchor, head } = selection ?? { anchor: 0, head: 0 }
  return {
    pointer: pointer && { ...pointer, pos: mapping.mapPos(pointer.pos) },
    selection: selection && {
      anchor: mapping.mapPos(anchor, anchor <= head ? 1 : -1),
      head: mapping.mapPos(head, head > anchor ? -1 : 1),
    },
  }
}
