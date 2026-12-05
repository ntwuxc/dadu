import type { DraftMap } from '../shared/codeDrafts'
import { desktopFetch } from './desktop'

let saved: Record<string, DraftMap> = Object.create(null)
let loaded = false
let sequence = Math.round(performance.timeOrigin * 1000)

export async function loadDesktopPractices(): Promise<void> {
  try {
    const response = await desktopFetch('/desktop/drafts', { signal: AbortSignal.timeout(2500) })
    if (!response.ok) return
    saved = Object.assign(Object.create(null), await response.json())
    loaded = true
  } catch {
    // Keep practice editing and export available if local storage fails.
  }
}

export function getDesktopPractice(lessonId: string): DraftMap {
  return saved[lessonId] ?? {}
}

export async function saveDesktopPractice(lessonId: string, drafts: DraftMap): Promise<boolean> {
  if (!loaded) return false
  const body = JSON.stringify({ lessonId, drafts, sequence: ++sequence })
  try {
    const response = await desktopFetch('/desktop/drafts', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body,
      keepalive: new Blob([body]).size < 60 * 1024,
    })
    return response.ok
  } catch {
    return false
  }
}
