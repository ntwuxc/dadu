import { diff } from '@codemirror/merge'

export interface CodeChange {
  from: number
  to: number
  insert: string
}

export function diffCode(oldText: string, newText: string): CodeChange[] {
  return diff(oldText, newText, { scanLimit: 1000, timeout: 20 }).map(({ fromA, toA, fromB, toB }) => ({
    from: fromA,
    to: toA,
    insert: newText.slice(fromB, toB),
  }))
}

// diffText returns a single CodeMirror-style change ({from,to,insert}) between
// two strings. Offsets are UTF-16 code units, matching CM6 and textarea APIs.
export function diffText(oldText: string, newText: string): CodeChange[] {
  if (oldText === newText) return []
  let start = 0
  const minLength = Math.min(oldText.length, newText.length)
  while (start < minLength && oldText.charCodeAt(start) === newText.charCodeAt(start)) {
    start++
  }
  let oldEnd = oldText.length
  let newEnd = newText.length
  while (
    oldEnd > start &&
    newEnd > start &&
    oldText.charCodeAt(oldEnd - 1) === newText.charCodeAt(newEnd - 1)
  ) {
    oldEnd--
    newEnd--
  }

  // Never split a UTF-16 surrogate pair at a change boundary.
  if (start > 0 && start < oldText.length && isLowSurrogate(oldText, start) && isHighSurrogate(oldText, start - 1)) {
    start--
  }
  if (oldEnd > start && oldEnd < oldText.length && isLowSurrogate(oldText, oldEnd) && isHighSurrogate(oldText, oldEnd - 1)) {
    oldEnd--
  }
  if (newEnd > start && newEnd < newText.length && isLowSurrogate(newText, newEnd) && isHighSurrogate(newText, newEnd - 1)) {
    newEnd--
  }
  return [{ from: start, to: oldEnd, insert: newText.slice(start, newEnd) }]
}

function isHighSurrogate(text: string, index: number): boolean {
  const code = text.charCodeAt(index)
  return code >= 0xd800 && code <= 0xdbff
}

function isLowSurrogate(text: string, index: number): boolean {
  const code = text.charCodeAt(index)
  return code >= 0xdc00 && code <= 0xdfff
}

// applyCodeChanges applies a batch of changes relative to the same base text.
// Applying from the highest offset down keeps earlier offsets valid.
export function applyCodeChanges(text: string, changes: CodeChange[]): string {
  let out = text
  const sorted = [...changes].sort((a, b) => b.from - a.from)
  for (const change of sorted) {
    const from = Math.max(0, Math.min(change.from, out.length))
    const to = Math.max(from, Math.min(change.to, out.length))
    out = out.slice(0, from) + change.insert + out.slice(to)
  }
  return out
}
