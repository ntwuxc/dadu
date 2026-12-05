import { onBeforeUnmount, onMounted, watch } from 'vue'
import { isPointerPosition, type PagePointer, type PointerPosition } from '../shared/pagePointer'

const MOVE_INTERVAL = 40
const REFRESH_INTERVAL = 1000

function pagePointerAt(point: PointerPosition): PagePointer | null {
  const pointer: PagePointer = { x: point.x / window.innerWidth, y: point.y / window.innerHeight }
  if (!isPointerPosition(pointer)) return null

  const target = document.elementFromPoint(point.x, point.y)
  // CodeMirror maps the cursor to the student's copy of the code.
  if (!target || target.closest('[data-shared-code-pointer]')) return null
  const anchor = target.closest<HTMLElement>('[data-classroom-pointer-anchor]')
  if (anchor) {
    const rect = anchor.getBoundingClientRect()
    const relative = { x: (point.x - rect.left) / rect.width, y: (point.y - rect.top) / rect.height }
    if (anchor.dataset.classroomPointerAnchor && isPointerPosition(relative)) {
      pointer.anchor = { id: anchor.dataset.classroomPointerAnchor, ...relative }
    }
  }
  return pointer
}

export function usePagePointer(enabled: () => boolean, scope: () => { revision: number; sectionId: string }) {
  let point: PointerPosition | null = null
  let timer: number | undefined
  let waitingForRefresh = false
  let sending = false
  let lastVisible = false
  let moved = false

  function schedule(delay = MOVE_INTERVAL) {
    if (sending) return
    if (timer !== undefined) {
      if (!waitingForRefresh || delay !== MOVE_INTERVAL) return
      window.clearTimeout(timer)
    }
    waitingForRefresh = delay === REFRESH_INTERVAL
    timer = window.setTimeout(() => {
      timer = undefined
      void broadcast()
    }, delay)
  }

  async function broadcast() {
    moved = false
    const pointer = point && enabled() ? pagePointerAt(point) : null
    if (pointer || lastVisible) {
      sending = true
      lastVisible = Boolean(pointer)
      const controller = new AbortController()
      const deadline = window.setTimeout(() => controller.abort(), REFRESH_INTERVAL)
      try {
        await fetch('/api/live/page-pointer', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ ...scope(), pointer }),
          keepalive: pointer === null,
          signal: controller.signal,
        })
      } catch {
        // Pointer updates are transient. Resume with the latest position.
      } finally {
        window.clearTimeout(deadline)
        sending = false
      }
    }
    if (moved) schedule()
    else if (point && enabled()) schedule(REFRESH_INTERVAL)
  }

  function update() {
    if (!point && !lastVisible) return
    moved = true
    schedule()
  }

  function move(event: PointerEvent) {
    if (event.pointerType === 'touch' || !enabled()) return
    point = { x: event.clientX, y: event.clientY }
    update()
  }

  function clear() {
    point = null
    update()
  }

  function onVisibilityChange() {
    if (document.hidden) clear()
  }

  watch(enabled, (active) => { if (!active) clear() }, { flush: 'sync' })
  onMounted(() => {
    window.addEventListener('pointermove', move, { capture: true, passive: true })
    window.addEventListener('pointerdown', move, { capture: true, passive: true })
    document.documentElement.addEventListener('pointerleave', clear)
    window.addEventListener('blur', clear)
    document.addEventListener('visibilitychange', onVisibilityChange)
    window.addEventListener('scroll', update, { capture: true, passive: true })
    window.addEventListener('resize', update)
  })
  onBeforeUnmount(() => {
    window.removeEventListener('pointermove', move, true)
    window.removeEventListener('pointerdown', move, true)
    document.documentElement.removeEventListener('pointerleave', clear)
    window.removeEventListener('blur', clear)
    document.removeEventListener('visibilitychange', onVisibilityChange)
    window.removeEventListener('scroll', update, true)
    window.removeEventListener('resize', update)
    window.clearTimeout(timer)
    timer = undefined
    clear()
  })
}
