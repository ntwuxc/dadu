<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { connectWS, getJSON, type WSMessage } from '../shared/api'
import { isDesktopStudent } from './desktop'
import { getDesktopPractice, saveDesktopPractice } from './desktopPractice'
import { monitorExecutionStartup, reportStudentExecutor } from '../shared/executionRuntime'
import { applyCodeChanges } from '../shared/codeChanges'
import { loadPractice, normalizeCode, rebasePractice, savePractice, type DraftMap } from '../shared/codeDrafts'
import type { Block, LessonDocument, PublishPayload } from '../shared/model'
import { isPointerPosition, type PointerPosition } from '../shared/pagePointer'
import { clampIndex } from '../shared/sections'
import BlockView from '../shared/BlockView.vue'
import StudentCodeBlock from './StudentCodeBlock.vue'

const doc = ref<LessonDocument | null>(null)
const sectionIndex = ref(0)
const revision = ref(0)
const connected = ref(false)
const lessonId = ref('')
const assetVersion = ref('')
const storageFailed = ref(false)
const codeDrafts = ref<DraftMap>(Object.create(null))
const openPractices = new Map<string, { drafts: DraftMap; storageFailed: boolean; saving?: boolean }>()
const liveCode = ref<Record<string, string>>(Object.create(null))
const liveVersions = ref<Record<string, number>>(Object.create(null))
const teacherPresence = ref<WSMessage | null>(null)
const teacherPointer = ref<WSMessage | null>(null)
const pointerPosition = ref<PointerPosition | null>(null)
const classroomCanvas = ref<HTMLElement | null>(null)

let classroomId = ''
let appliedSequence = -1
let latestSequence = -1
let syncRequest: AbortController | undefined
const initialRequest = new AbortController()
const executorStartup = new AbortController()
let syncTimer: number | undefined
let reportTimer: number | undefined
let pointerExpiry: number | undefined
let socket: ReturnType<typeof connectWS> | undefined

const activeSection = computed(() => doc.value?.sections[sectionIndex.value])

function positionTeacherPointer() {
  const message = teacherPointer.value
  const pointer = message?.pointer
  pointerPosition.value = null
  if (!connected.value || !pointer || message.revision !== revision.value ||
      message.sectionId !== activeSection.value?.id || !isPointerPosition(pointer)) return

  const anchor = pointer.anchor
  if (!anchor) {
    pointerPosition.value = { x: pointer.x * window.innerWidth, y: pointer.y * window.innerHeight }
    return
  }

  const canvas = classroomCanvas.value
  if (!canvas || !isPointerPosition(anchor)) return
  const target = canvas.querySelector(`[data-classroom-pointer-anchor="${CSS.escape(anchor.id)}"]`)
  if (!target) return
  const bounds = canvas.getBoundingClientRect()
  const rect = target.getBoundingClientRect()
  const x = rect.left + anchor.x * rect.width
  const y = rect.top + anchor.y * rect.height
  if (rect.width > 0 && rect.height > 0 &&
      x >= Math.max(0, bounds.left) && x < Math.min(window.innerWidth, bounds.right) &&
      y >= Math.max(0, bounds.top) && y < Math.min(window.innerHeight, bounds.bottom)) {
    pointerPosition.value = { x, y }
  }
}

function clearTeacherPointer() {
  window.clearTimeout(pointerExpiry)
  teacherPointer.value = null
}

watch([teacherPointer, connected, revision, activeSection], positionTeacherPointer, { flush: 'post' })

function baselineFor(block: Block): string {
  return liveCode.value[block.id] ?? block.code ?? ''
}

function codeFor(block: Block): string {
  const draft = codeDrafts.value[block.id]
  return (typeof draft === 'string' ? draft : draft?.code) ?? normalizeCode(baselineFor(block))
}

function presenceFor(block: Block) {
  const message = teacherPresence.value
  if (connected.value && message?.blockId === block.id && message.revision === revision.value &&
      message.version === (liveVersions.value[block.id] ?? 0)) {
    return message.presence
  }
  return null
}

function persistPractice() {
  const id = lessonId.value
  const practice = { drafts: codeDrafts.value, storageFailed: storageFailed.value, saving: isDesktopStudent }
  openPractices.set(id, practice)
  function updateSaveStatus(ok: boolean) {
    if (openPractices.get(id) !== practice) return
    practice.storageFailed = !ok
    practice.saving = false
    if (lessonId.value === id) storageFailed.value = !ok
  }
  if (isDesktopStudent) void saveDesktopPractice(id, practice.drafts).then(updateSaveStatus)
  else updateSaveStatus(savePractice(id, practice.drafts))
}

function updatePractice(block: Block, code: string) {
  const baseline = normalizeCode(baselineFor(block))
  if (code === baseline) delete codeDrafts.value[block.id]
  else codeDrafts.value[block.id] = { baseline, code }
  persistPractice()
}

function downloadPractice() {
  const text = Object.entries(codeDrafts.value)
    .map(([id, draft]) => `## ${id}\n${typeof draft === 'string' ? draft : draft.code}\n`).join('\n')
  const url = URL.createObjectURL(new Blob([text], { type: 'text/plain;charset=utf-8' }))
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = 'dadu-课堂练习.txt'
  document.body.appendChild(anchor)
  anchor.click()
  anchor.remove()
  window.setTimeout(() => URL.revokeObjectURL(url), 1000)
}

function adoptPublished(payload: PublishPayload) {
  const nextLessonId = payload.lessonId ?? ''
  if (nextLessonId !== lessonId.value) {
    lessonId.value = nextLessonId
    const practice = openPractices.get(nextLessonId)
    const stored = isDesktopStudent ? getDesktopPractice(nextLessonId) : loadPractice(nextLessonId)
    codeDrafts.value = practice?.drafts ?? Object.assign(Object.create(null), stored)
    storageFailed.value = practice?.storageFailed ?? false
  }
  doc.value = payload.document ?? null
  liveCode.value = Object.assign(Object.create(null), payload.liveCode)
  liveVersions.value = Object.assign(Object.create(null), payload.liveCodeVersion)
  let draftsUpdated = false
  for (const section of doc.value?.sections ?? []) {
    for (const block of section.blocks) {
      const draft = codeDrafts.value[block.id]
      if (block.kind !== 'code' || draft === undefined) continue
      const baseline = normalizeCode(baselineFor(block))
      const updated = typeof draft === 'string'
        ? { baseline, code: normalizeCode(draft) }
        : rebasePractice(draft, baseline)
      if (updated === draft) continue
      codeDrafts.value[block.id] = updated
      draftsUpdated = true
    }
  }
  if (draftsUpdated) persistPractice()
  assetVersion.value = payload.assetVersion ?? ''
  revision.value = payload.revision
  sectionIndex.value = clampIndex(payload.sectionIndex ?? 0, doc.value?.sections.length ?? 0)
  appliedSequence = payload.sequence
  if ((teacherPresence.value?.sequence ?? Infinity) < appliedSequence) teacherPresence.value = null
}

function stopSync() {
  if (syncTimer !== undefined) window.clearTimeout(syncTimer)
  syncTimer = undefined
  syncRequest?.abort()
  syncRequest = undefined
  connected.value = false
  teacherPresence.value = null
  clearTeacherPointer()
}

async function synchronize() {
  if (syncRequest || syncTimer !== undefined) return
  const controller = new AbortController()
  syncRequest = controller
  connected.value = false
  let retryDelay = 0
  try {
    const payload = await getJSON<PublishPayload>('/api/publish', controller.signal)
    if (controller.signal.aborted) return
    if (payload.classroomId === classroomId && payload.sequence >= latestSequence) {
      adoptPublished(payload)
      connected.value = true
      if (payload.hasPublished) socket?.acknowledge(classroomId, payload.revision)
    } else if (payload.classroomId !== classroomId) {
      retryDelay = 2000
    }
  } catch {
    retryDelay = 2000
  } finally {
    if (syncRequest === controller) {
      syncRequest = undefined
      if (!connected.value) {
        syncTimer = window.setTimeout(() => {
          syncTimer = undefined
          void synchronize()
        }, retryDelay)
      }
    }
  }
}

function onWSMessage(msg: WSMessage) {
  if (msg.type === 'page-pointer') {
    if (msg.classroomId !== classroomId) return
    clearTeacherPointer()
    if (msg.pointer) {
      teacherPointer.value = msg
      pointerExpiry = window.setTimeout(clearTeacherPointer, 3000)
    }
    return
  }
  if (!msg.classroomId || msg.sequence === undefined) return
  if (msg.type === 'hello') {
    initialRequest.abort()
    stopSync()
    classroomId = msg.classroomId
    latestSequence = msg.sequence
    appliedSequence = -1
    void synchronize()
    return
  }
  if (msg.type === 'code-presence') {
    if (msg.classroomId === classroomId && msg.sequence >= appliedSequence) teacherPresence.value = msg
    return
  }
  if (msg.classroomId !== classroomId || msg.sequence <= appliedSequence) return
  latestSequence = Math.max(latestSequence, msg.sequence)
  if (!connected.value || msg.sequence !== appliedSequence + 1 ||
      msg.type === 'publish' || msg.revision !== revision.value) {
    void synchronize()
    return
  }
  if (msg.type === 'section' && doc.value && msg.sectionId) {
    const nextIndex = doc.value.sections.findIndex((section) => section.id === msg.sectionId)
    if (nextIndex < 0) {
      void synchronize()
      return
    }
    sectionIndex.value = nextIndex
    if ((teacherPresence.value?.sequence ?? Infinity) < msg.sequence) teacherPresence.value = null
  }
  if (msg.type === 'code' && msg.blockId && msg.changes) {
    const block = doc.value?.sections.flatMap((section) => section.blocks)
      .find((item) => item.id === msg.blockId && item.kind === 'code')
    if (!block || msg.version !== (liveVersions.value[msg.blockId] ?? 0) + 1) {
      void synchronize()
      return
    }
    const previous = normalizeCode(baselineFor(block))
    const next = applyCodeChanges(previous, msg.changes)
    liveCode.value[msg.blockId] = next
    liveVersions.value[msg.blockId] = msg.version
    const draft = codeDrafts.value[msg.blockId]
    if (draft !== undefined) {
      const baseline = normalizeCode(previous)
      const practice = typeof draft === 'string' ? { baseline, code: normalizeCode(draft) } : draft
      const nextBaseline = normalizeCode(next)
      const exactChanges = practice.baseline === previous && next === nextBaseline ? msg.changes : undefined
      const merged = rebasePractice(practice, nextBaseline, exactChanges)
      updatePractice(block, merged.code)
    }
  }
  appliedSequence = msg.sequence
}

function reportCapabilities() {
  void reportStudentExecutor()
}

function onBeforeUnload(event: BeforeUnloadEvent) {
  if (!Array.from(openPractices.values()).some((practice) => practice.storageFailed || practice.saving)) return
  event.preventDefault()
  event.returnValue = ''
}

onMounted(() => {
  void getJSON<PublishPayload>('/api/publish', initialRequest.signal).then((payload) => {
    if (!initialRequest.signal.aborted) adoptPublished(payload)
  }).catch(() => {
    // The WebSocket hello will retry from the current classroom state.
  })
  socket = connectWS(onWSMessage, stopSync)
  const startup = monitorExecutionStartup(executorStartup.signal)
  if (isDesktopStudent) {
    void startup.then(() => {
      if (!executorStartup.signal.aborted) reportCapabilities()
    })
    reportTimer = window.setInterval(reportCapabilities, 60_000)
  }
  window.addEventListener('focus', reportCapabilities)
  window.addEventListener('beforeunload', onBeforeUnload)
  window.addEventListener('scroll', positionTeacherPointer, { capture: true, passive: true })
  window.addEventListener('resize', positionTeacherPointer)
})

onBeforeUnmount(() => {
  socket?.close()
  executorStartup.abort()
  initialRequest.abort()
  stopSync()
  window.removeEventListener('focus', reportCapabilities)
  window.removeEventListener('beforeunload', onBeforeUnload)
  window.removeEventListener('scroll', positionTeacherPointer, true)
  window.removeEventListener('resize', positionTeacherPointer)
  if (reportTimer !== undefined) window.clearInterval(reportTimer)
})
</script>

<template>
  <div v-if="!doc" class="waiting-screen">
    <div class="waiting-card">
      <div class="waiting-mark">d</div>
      <span class="eyebrow">dadu 课堂</span>
      <h1>{{ connected ? '正在等待老师开始课堂' : '正在连接课堂…' }}</h1>
      <p>内容发布后会自动出现在这里。</p>
    </div>
  </div>

  <div v-else class="student-shell">
    <header class="student-topbar">
      <div class="topbar-group topbar-identity">
        <div class="brand-mark" aria-hidden="true">d</div>
        <strong class="brand-name">dadu</strong>
        <span class="brand-role">学生端</span>
      </div>
      <div class="student-session">
        <span class="live-dot" :class="{ connected }"></span>
        <span>{{ connected ? '课堂已连接' : '课堂重连或同步中…' }}</span>
        <button v-if="Object.keys(codeDrafts).length" class="app-btn compact" @click="downloadPractice">导出练习</button>
        <span class="student-revision">v{{ revision }}</span>
      </div>
    </header>

    <main ref="classroomCanvas" class="student-canvas">
      <p v-if="storageFailed" role="status">浏览器无法保存练习，请在离开页面前导出。</p>
      <p v-if="!activeSection">当前课件没有教学段落。</p>
      <article v-if="activeSection" class="document-page student-page">
        <header class="document-heading" data-classroom-pointer-anchor="heading">
          <span class="section-kicker">第 {{ sectionIndex + 1 }} 段</span>
          <h1 class="document-title-static">{{ doc?.title || '课堂内容' }}</h1>
          <h2 class="section-title-static">{{ activeSection.title || '未命名段落' }}</h2>
        </header>

        <div class="block-list">
          <div
            v-for="block in activeSection.blocks"
            :key="`${lessonId}:${block.id}`"
            class="block-frame student-block"
            :data-classroom-pointer-anchor="`block:${block.id}`"
          >
            <BlockView :block="block" :asset-version="assetVersion">
              <template #code>
                <StudentCodeBlock
                  :code="codeFor(block)"
                  :teacher-code="normalizeCode(baselineFor(block))"
                  :teacher-presence="presenceFor(block)"
                  :language="block.language ?? ''"
                  :caption="block.caption"
                  @update="updatePractice(block, $event)"
                />
              </template>
            </BlockView>
          </div>
        </div>
      </article>
    </main>
  </div>
  <div
    v-if="pointerPosition"
    class="classroom-teacher-pointer"
    :style="{ left: `${pointerPosition.x}px`, top: `${pointerPosition.y}px` }"
    aria-hidden="true"
  >
    <span class="cm-teacher-pointer"></span>
    <span class="classroom-teacher-pointer-label">老师</span>
  </div>
</template>

<style scoped>
.classroom-teacher-pointer {
  position: fixed;
  z-index: 1601;
  display: flex;
  align-items: flex-start;
  pointer-events: none;
}

.classroom-teacher-pointer .cm-teacher-pointer {
  position: relative;
  width: 24px;
  height: 30px;
}

.classroom-teacher-pointer-label {
  padding: 1px 6px;
  border-radius: 5px;
  background: #ffca57;
  color: #392600;
  font-size: 12px;
  white-space: nowrap;
}
</style>
