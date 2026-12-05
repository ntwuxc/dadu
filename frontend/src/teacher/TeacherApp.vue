<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { getJSON, postBinary, sendJSON } from '../shared/api'
import type { Block, LessonDocument, RosterStudent, Section, StatePayload } from '../shared/model'
import {
  emptyDocument,
  newCodeBlock,
  newID,
  newSection,
  newTableBlock,
  newTextBlock,
} from '../shared/model'
import { clampIndex, reorderSections, sectionPreview } from '../shared/sections'
import type { CodeChange } from '../shared/codeChanges'
import type { CodePresence } from '../shared/codePresence'
import BlockView from '../shared/BlockView.vue'
import CodeMirrorEditor from '../shared/CodeMirrorEditor.vue'
import CodeRunPanel from '../shared/CodeRunPanel.vue'
import { monitorExecutionStartup } from '../shared/executionRuntime'
import { usePagePointer } from './pagePointer'

type InsertKind = 'text' | 'code' | 'table'
type InspectorTab = 'content' | 'students'
type WindowAction = 'minimize' | 'toggle' | 'close'

const nativeWindow = window as unknown as {
  __daduWin?: (action: WindowAction) => Promise<boolean>
}
const hasWindowControls = typeof nativeWindow.__daduWin === 'function'

const doc = reactive<LessonDocument>(emptyDocument())
const state = reactive<StatePayload>({
  ok: true,
  title: '',
  lessonId: '',
  classroomHasPublished: false,
  revision: 0,
  hasPublished: false,
  path: '',
  schemaVersion: 1,
})

const status = ref('加载中…')
const publishing = ref(false)
const fileBusy = ref(false)
const busy = computed(() => publishing.value || fileBusy.value || !state.lessonId)
const savedSignature = ref('')
const publishedSignature = ref('')
const openFileInput = ref<HTMLInputElement | null>(null)
const imageInput = ref<HTMLInputElement | null>(null)
const canvasScroll = ref<HTMLElement | null>(null)

const activeIndex = ref(0)
const editMode = ref(true)
const selectedBlockId = ref<string | null>(null)
const editingBlockId = ref<string | null>(null)
const inspectorTab = ref<InspectorTab>('content')
const outlineOpen = ref(false)
const inspectorOpen = ref(false)
const dragFrom = ref<number | null>(null)
const dragOver = ref<number | null>(null)
const pendingImageIndex = ref<number | null>(null)
const pendingReplaceId = ref<string | null>(null)
const windowMaximized = ref(hasWindowControls)

const undoStack = ref<LessonDocument[]>([])
const redoStack = ref<LessonDocument[]>([])
let groupedMutation = false

const liveCode = reactive<Record<string, string>>({})
const liveVersion = reactive<Record<string, number>>({})
const blockViews = new Map<string, InstanceType<typeof BlockView>>()

function signature(document: LessonDocument): string {
  return JSON.stringify([document.formatVersion, document.title, document.sections])
}

const documentSignature = computed(() => signature(doc))
const dirty = computed(
  () => !!savedSignature.value && documentSignature.value !== savedSignature.value,
)
const draftAhead = computed(
  () => !!publishedSignature.value && documentSignature.value !== publishedSignature.value,
)

const activeSection = computed<Section>(
  () => (doc.sections[activeIndex.value] ?? doc.sections[0]) as Section,
)

usePagePointer(
  () => !editMode.value && state.hasPublished && !publishing.value,
  () => ({ revision: state.revision, sectionId: activeSection.value.id }),
)

const selectedBlock = computed<Block | null>(
  () => activeSection.value.blocks.find((block) => block.id === selectedBlockId.value) ?? null,
)

const selectedBlockIndex = computed(() =>
  selectedBlock.value ? activeSection.value.blocks.indexOf(selectedBlock.value) : -1,
)

const toc = computed(() =>
  doc.sections.map((section, index) => ({
    index,
    title: section.title,
    preview: sectionPreview(section),
    count: section.blocks.length,
  })),
)

const fileName = computed(() => {
  const path = state.path.replace(/\\/g, '/')
  return path ? path.slice(path.lastIndexOf('/') + 1) : ''
})

const saveStateText = computed(() => {
  if (dirty.value) return '有未保存修改'
  if (draftAhead.value) return '草稿已保存 · 比发布版本新'
  return '所有修改已保存'
})

const publishStateText = computed(() =>
  state.hasPublished ? `已发布 v${state.revision}`
    : state.classroomHasPublished ? `课堂正在广播另一份课件（v${state.revision}）` : '尚未发布',
)

const onlineStudents = computed(() => students.value.filter((student) => student.online).length)

function cloneDocument(value: LessonDocument): LessonDocument {
  return JSON.parse(JSON.stringify(value)) as LessonDocument
}

function applyDocument(next: LessonDocument) {
  doc.formatVersion = next.formatVersion
  doc.title = next.title
  doc.sections.splice(0, doc.sections.length, ...cloneDocument(next).sections)
  ensureSections()
}

function ensureSections() {
  if (doc.sections.length === 0) doc.sections.push(newSection())
  activeIndex.value = clampIndex(activeIndex.value, doc.sections.length)
}

function recordHistory() {
  undoStack.value.push(cloneDocument(doc))
  if (undoStack.value.length > 60) undoStack.value.shift()
  redoStack.value = []
}

function beginGroupedMutation() {
  if (groupedMutation) return
  recordHistory()
  groupedMutation = true
}

function endGroupedMutation() {
  groupedMutation = false
}

function markDirty() {
  // Save state is derived from the document signature after each committed
  // model mutation. Raw keystrokes stay inside the editing surface until the
  // user leaves it, which keeps caret, IME and undo behavior stable.
}

function setBlockViewRef(id: string, element: unknown) {
  if (element) blockViews.set(id, element as InstanceType<typeof BlockView>)
  else blockViews.delete(id)
}

function commitActiveEdit() {
  const id = editingBlockId.value
  if (id) blockViews.get(id)?.commit()
}

async function load() {
  try {
    const [documentRes, stateRes] = await Promise.all([
      getJSON<{ ok: boolean; document: LessonDocument }>('/api/document'),
      getJSON<StatePayload>('/api/state'),
    ])
    applyDocument(documentRes.document)
    Object.assign(state, stateRes)
    liveQueues.clear()
    for (const key of Object.keys(liveCode)) delete liveCode[key]
    Object.assign(liveCode, stateRes.liveCode ?? {})
    for (const key of Object.keys(liveVersion)) delete liveVersion[key]
    Object.assign(liveVersion, stateRes.liveCodeVersion ?? {})
    activeIndex.value = clampIndex(stateRes.sectionIndex ?? 0, doc.sections.length)
    selectedBlockId.value = null
    editingBlockId.value = null
    blockViews.clear()
    undoStack.value = []
    redoStack.value = []
    savedSignature.value = documentSignature.value
    publishedSignature.value = state.publishedDocument ? signature(state.publishedDocument) : ''
    status.value = '已就绪'
  } catch (err) {
    status.value = `加载失败：${(err as Error).message}`
  }
}

function snapshotDraft() {
  commitActiveEdit()
  endGroupedMutation()
  return cloneDocument(doc)
}

async function persistDocument() {
  const document = snapshotDraft()
  await sendJSON('/api/document', 'PUT', { document, lessonId: state.lessonId })
  return signature(document)
}

async function save() {
  if (busy.value) return
  fileBusy.value = true
  try {
    const saved = await persistDocument()
    if (!state.path) {
      await downloadExport()
      status.value = '草稿已保存到当前课堂，并导出 .dadu 副本'
    } else {
      status.value = '草稿已保存'
    }
    savedSignature.value = saved
  } catch (err) {
    status.value = `保存失败：${(err as Error).message}`
  } finally {
    fileBusy.value = false
  }
}

async function publish() {
  if (busy.value) return
  publishing.value = true
  try {
    const document = snapshotDraft()
    const res = await sendJSON<{ ok: boolean; revision: number }>('/api/publish', 'POST', {
      document, lessonId: state.lessonId, sectionId: activeSection.value?.id,
    })
    state.revision = res.revision
    state.hasPublished = true
    state.classroomHasPublished = true
    state.publishedDocument = document
    publishedSignature.value = signature(document)
    if (state.path) savedSignature.value = publishedSignature.value
    liveQueues.clear()
    for (const key of Object.keys(liveCode)) delete liveCode[key]
    for (const key of Object.keys(liveVersion)) delete liveVersion[key]
    status.value = `已发布为学生可见版本（v${res.revision}）`
    void loadRoster()
  } catch (err) {
    status.value = `发布失败：${(err as Error).message}`
  } finally {
    publishing.value = false
  }
}

function confirmDiscardDraft(): boolean {
  commitActiveEdit()
  return !dirty.value || window.confirm('当前备课有未保存修改。确定放弃修改并继续？')
}

async function newLesson() {
  if (busy.value || !confirmDiscardDraft()) return
  const title = window.prompt('课程标题', '未命名课程')
  if (title === null) return
  fileBusy.value = true
  try {
    await sendJSON('/api/lesson/new', 'POST', { title })
    await load()
    setMode('edit')
  } catch (err) {
    status.value = `新建失败：${(err as Error).message}`
  } finally {
    fileBusy.value = false
  }
}

async function openLesson() {
  if (busy.value) return
  const pick = (window as unknown as { __daduPickOpen?: () => Promise<string> }).__daduPickOpen
  if (!pick) {
    openFileInput.value?.click()
    return
  }
  fileBusy.value = true
  try {
    const path = await pick()
    if (!path || !confirmDiscardDraft()) return
    await sendJSON('/api/lesson/open', 'POST', { path })
    await load()
    setMode('edit')
  } catch (err) {
    status.value = `打开失败：${(err as Error).message}`
  } finally {
    fileBusy.value = false
  }
}

async function onOpenFile(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || busy.value || !confirmDiscardDraft()) return
  fileBusy.value = true
  try {
    const buffer = await file.arrayBuffer()
    await postBinary('/api/lesson/import', buffer)
    await load()
    setMode('edit')
    status.value = `已打开 ${file.name}（未绑定服务器路径，保存将下载副本）`
  } catch (err) {
    status.value = `打开失败：${(err as Error).message}`
  } finally {
    fileBusy.value = false
  }
}

async function downloadExport(draft?: LessonDocument) {
  const options: RequestInit = draft ? {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ document: draft, lessonId: state.lessonId }),
  } : { cache: 'no-store' }
  const res = await fetch('/api/lesson/export', options)
  if (!res.ok) throw new Error(`导出失败：${res.status}`)
  const blob = await res.blob()
  const url = URL.createObjectURL(blob)
  const name = (draft?.title || doc.title || 'lesson').replace(/[\\/:*?"<>|]/g, '_') + '.dadu'
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = name
  document.body.appendChild(anchor)
  anchor.click()
  anchor.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

async function saveAs() {
  if (busy.value) return
  fileBusy.value = true
  try {
    const document = snapshotDraft()
    const pick = (window as unknown as { __daduPickSave?: (s: string) => Promise<string> })
      .__daduPickSave
    if (pick) {
      const path = await pick(document.title + '.dadu')
      if (!path) return
      const res = await sendJSON<{ ok: boolean; path: string }>('/api/lesson/save-as', 'POST', {
        path, document, lessonId: state.lessonId,
      })
      state.path = res.path
      status.value = '已另存为'
    } else {
      await downloadExport(document)
      status.value = '已导出 .dadu 副本'
    }
    savedSignature.value = signature(document)
  } catch (err) {
    status.value = `导出失败：${(err as Error).message}`
  } finally {
    fileBusy.value = false
  }
}

function undo() {
  commitActiveEdit()
  endGroupedMutation()
  const previous = undoStack.value.pop()
  if (!previous) return
  redoStack.value.push(cloneDocument(doc))
  applyDocument(previous)
  selectedBlockId.value = null
  editingBlockId.value = null
  blockViews.clear()
  markDirty()
  status.value = '已撤销'
}

function redo() {
  commitActiveEdit()
  endGroupedMutation()
  const next = redoStack.value.pop()
  if (!next) return
  undoStack.value.push(cloneDocument(doc))
  applyDocument(next)
  selectedBlockId.value = null
  editingBlockId.value = null
  blockViews.clear()
  markDirty()
  status.value = '已重做'
}

function selectSection(index: number) {
  commitActiveEdit()
  activeIndex.value = clampIndex(index, doc.sections.length)
  selectedBlockId.value = null
  editingBlockId.value = null
  inspectorTab.value = 'content'
  void syncSection(activeIndex.value)
  canvasScroll.value?.scrollTo({ top: 0, behavior: 'smooth' })
  if (window.innerWidth < 900) outlineOpen.value = false
}

let sectionSyncChain: Promise<void> = Promise.resolve()

function syncSection(index: number) {
  const sectionId = doc.sections[index]?.id
  const lessonId = state.lessonId
  if (!sectionId || !lessonId) return
  sectionSyncChain = sectionSyncChain
    .catch(() => {})
    .then(async () => {
      if (lessonId !== state.lessonId) return
      try {
        await sendJSON('/api/section', 'POST', { index, lessonId, sectionId })
      } catch (err) {
        if (lessonId === state.lessonId) status.value = `段落同步失败：${(err as Error).message}`
      }
    })
}

function setMode(mode: 'edit' | 'teach') {
  const next = mode === 'edit'
  if (editMode.value === next) return
  if (!next) commitActiveEdit()
  endGroupedMutation()
  editMode.value = next
  selectedBlockId.value = null
  editingBlockId.value = null
  inspectorOpen.value = false
}

function selectBlock(id: string) {
  if (selectedBlockId.value !== id) commitActiveEdit()
  selectedBlockId.value = id
  inspectorTab.value = 'content'
}

function beginBlockEdit(id: string) {
  if (editingBlockId.value && editingBlockId.value !== id) commitActiveEdit()
  selectedBlockId.value = id
  editingBlockId.value = id
}

function commitText(block: Block, html: string) {
  if (editingBlockId.value !== block.id) return
  const changed = (block.html ?? '') !== html
  if (changed) {
    recordHistory()
    block.html = html
    markDirty()
  }
  editingBlockId.value = null
}

function updateCell(block: Block, row: number, column: number, value: string) {
  if (!block.rows?.[row] || block.rows[row][column] === value) return
  recordHistory()
  block.rows[row][column] = value
  markDirty()
}

function updateCaption(block: Block, value: string) {
  if ((block.caption ?? '') === value) return
  recordHistory()
  block.caption = value
  markDirty()
}

function onDocumentTitleInput(event: Event) {
  const value = (event.target as HTMLInputElement).value
  if (doc.title === value) return
  beginGroupedMutation()
  doc.title = value
  markDirty()
}

function onSectionTitleInput(event: Event) {
  const value = (event.target as HTMLInputElement).value
  if (activeSection.value.title === value) return
  beginGroupedMutation()
  activeSection.value.title = value
  markDirty()
}

function addBlock(kind: InsertKind, index = activeSection.value.blocks.length) {
  commitActiveEdit()
  recordHistory()
  const block =
    kind === 'text'
      ? newTextBlock()
      : kind === 'code'
        ? newCodeBlock()
        : newTableBlock()
  activeSection.value.blocks.splice(clampIndex(index, activeSection.value.blocks.length + 1), 0, block)
  selectedBlockId.value = block.id
  editingBlockId.value = kind === 'text' ? block.id : null
  inspectorTab.value = 'content'
  markDirty()
}

function duplicateBlock(block: Block) {
  commitActiveEdit()
  const index = activeSection.value.blocks.indexOf(block)
  if (index < 0) return
  recordHistory()
  const copy = JSON.parse(JSON.stringify(block)) as Block
  copy.id = newID('blk')
  activeSection.value.blocks.splice(index + 1, 0, copy)
  selectedBlockId.value = copy.id
  editingBlockId.value = null
  markDirty()
  status.value = '已复制内容块'
}

function moveBlock(block: Block, delta: number) {
  commitActiveEdit()
  const blocks = activeSection.value.blocks
  const index = blocks.indexOf(block)
  const target = index + delta
  if (index < 0 || target < 0 || target >= blocks.length) return
  recordHistory()
  const [moved] = blocks.splice(index, 1)
  blocks.splice(target, 0, moved)
  selectedBlockId.value = block.id
  markDirty()
}

function removeBlock(block: Block) {
  commitActiveEdit()
  const index = activeSection.value.blocks.indexOf(block)
  if (index < 0) return
  recordHistory()
  activeSection.value.blocks.splice(index, 1)
  selectedBlockId.value = null
  editingBlockId.value = null
  markDirty()
}

function addTableRow(block: Block) {
  recordHistory()
  const width = block.rows?.[0]?.length ?? 2
  block.rows = [...(block.rows ?? []), Array.from({ length: width }, () => '')]
  markDirty()
}

function addTableColumn(block: Block) {
  recordHistory()
  const rows = block.rows ?? [['', '']]
  block.rows = rows.map((row) => [...row, ''])
  markDirty()
}

function removeLastTableRow(block: Block) {
  if (!block.rows || block.rows.length <= 1) return
  recordHistory()
  block.rows = block.rows.slice(0, -1)
  markDirty()
}

function setBlockLanguage(block: Block, event: Event) {
  const value = (event.target as HTMLSelectElement).value
  if ((block.language ?? '') === value) return
  recordHistory()
  block.language = value
  markDirty()
}

function onImageAltInput(block: Block, event: Event) {
  const value = (event.target as HTMLInputElement).value
  if ((block.alt ?? '') === value) return
  beginGroupedMutation()
  block.alt = value
  markDirty()
}

function onImageCaptionInput(block: Block, event: Event) {
  const value = (event.target as HTMLInputElement).value
  if ((block.caption ?? '') === value) return
  beginGroupedMutation()
  block.caption = value
  markDirty()
}

function addSection() {
  commitActiveEdit()
  recordHistory()
  doc.sections.push(newSection())
  activeIndex.value = doc.sections.length - 1
  selectedBlockId.value = null
  editingBlockId.value = null
  editMode.value = true
  markDirty()
  void syncSection(activeIndex.value)
}

function removeSection(index: number) {
  if (doc.sections.length <= 1) return
  const target = doc.sections[index]
  if (!window.confirm(`删除段落“${target?.title || '未命名段落'}”？`)) return
  commitActiveEdit()
  recordHistory()
  doc.sections.splice(index, 1)
  activeIndex.value = clampIndex(activeIndex.value, doc.sections.length)
  selectedBlockId.value = null
  editingBlockId.value = null
  markDirty()
  void syncSection(activeIndex.value)
}

function applyReorder(from: number, to: number) {
  if (from === to) return
  commitActiveEdit()
  recordHistory()
  const selectedID = doc.sections[activeIndex.value]?.id
  const next = reorderSections(doc.sections, from, to)
  doc.sections.splice(0, doc.sections.length, ...next)
  if (selectedID) {
    const found = doc.sections.findIndex((section) => section.id === selectedID)
    if (found >= 0) activeIndex.value = found
  }
  markDirty()
  void syncSection(activeIndex.value)
}

function moveSection(index: number, delta: number) {
  const target = index + delta
  if (target < 0 || target >= doc.sections.length) return
  applyReorder(index, target)
}

function onDragStart(index: number, event: DragEvent) {
  dragFrom.value = index
  if (event.dataTransfer) {
    event.dataTransfer.effectAllowed = 'move'
    event.dataTransfer.setData('text/plain', String(index))
  }
}

function onDragOver(index: number, event: DragEvent) {
  event.preventDefault()
  dragOver.value = index
}

function onDrop(index: number) {
  if (dragFrom.value === null) return
  applyReorder(dragFrom.value, index)
  dragFrom.value = null
  dragOver.value = null
}

function onDragEnd() {
  dragFrom.value = null
  dragOver.value = null
}

function pickImage(index = activeSection.value.blocks.length, replaceId?: string) {
  pendingImageIndex.value = index
  pendingReplaceId.value = replaceId ?? null
  imageInput.value?.click()
}

async function uploadAsset(file: File): Promise<string> {
  const dataURL = await new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(reader.result as string)
    reader.onerror = () => reject(reader.error ?? new Error('读取图片失败'))
    reader.readAsDataURL(file)
  })
  const base64 = dataURL.slice(dataURL.indexOf(',') + 1)
  const result = await sendJSON<{ ok: boolean; id: string }>('/api/assets', 'POST', {
    mime: file.type,
    data: base64,
  })
  return result.id
}

async function insertImage(file: File, index: number) {
  try {
    status.value = '正在上传图片…'
    const assetId = await uploadAsset(file)
    recordHistory()
    const block: Block = {
      id: newID('blk'),
      kind: 'image',
      assetId,
      mime: file.type,
      alt: file.name,
    }
    activeSection.value.blocks.splice(
      clampIndex(index, activeSection.value.blocks.length),
      0,
      block,
    )
    selectedBlockId.value = block.id
    inspectorTab.value = 'content'
    markDirty()
    status.value = '图片已插入'
  } catch (err) {
    status.value = `图片上传失败：${(err as Error).message}`
  }
}

async function replaceImage(file: File, block: Block) {
  try {
    status.value = '正在替换图片…'
    const assetId = await uploadAsset(file)
    recordHistory()
    block.assetId = assetId
    block.mime = file.type
    if (!block.alt) block.alt = file.name
    selectedBlockId.value = block.id
    markDirty()
    status.value = '图片已替换'
  } catch (err) {
    status.value = `图片替换失败：${(err as Error).message}`
  }
}

async function onImagePicked(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  const replaceId = pendingReplaceId.value
  const index = pendingImageIndex.value ?? activeSection.value.blocks.length
  pendingImageIndex.value = null
  pendingReplaceId.value = null
  if (replaceId) {
    const block = activeSection.value.blocks.find((item) => item.id === replaceId)
    if (block) await replaceImage(file, block)
    return
  }
  await insertImage(file, index)
}

function onPasteImage(block: Block, file: File) {
  const index = activeSection.value.blocks.indexOf(block)
  void insertImage(file, index >= 0 ? index + 1 : activeSection.value.blocks.length)
}

function onBlockCodeChange(block: Block, _changes: CodeChange[], value: string) {
  if ((block.code ?? '') === value) return
  beginGroupedMutation()
  block.code = value
  markDirty()
}

const publishedBlocks = computed(() => new Map(
  state.publishedDocument?.sections.flatMap((section) =>
    section.blocks.filter((block) => block.kind === 'code').map((block) => [block.id, block] as const),
  ),
))

function teachingCode(block: Block): string {
  return liveCode[block.id] ?? publishedBlocks.value.get(block.id)?.code ?? block.code ?? ''
}

const liveQueues = new Map<string, CodeChange[][]>()
let presenceBlock = ''
let pendingPresence: { blockId: string; revision: number; lessonId: string; presence: CodePresence | null } | undefined
let presenceTimer: number | undefined
let sendingPresence = false

function onTeachingPresence(blockId: string, presence: CodePresence | null) {
  if (presence) {
    if (editMode.value || publishing.value || !publishedBlocks.value.has(blockId)) return
    presenceBlock = blockId
  } else {
    if (presenceBlock !== blockId) return
    presenceBlock = ''
  }
  pendingPresence = { blockId, presence, revision: state.revision, lessonId: state.lessonId }
  scheduleTeachingPresence()
}

function scheduleTeachingPresence() {
  if (!pendingPresence || sendingPresence || presenceTimer !== undefined ||
      (pendingPresence.presence && liveQueues.has(pendingPresence.blockId))) return
  presenceTimer = window.setTimeout(() => {
    presenceTimer = undefined
    void sendTeachingPresence()
  }, 40)
}

async function sendTeachingPresence() {
  sendingPresence = true
  try {
    await sectionSyncChain
    const next = pendingPresence
    if (!next || (next.presence && liveQueues.has(next.blockId))) return
    pendingPresence = undefined
    if (next.revision !== state.revision || next.lessonId !== state.lessonId) return
    await sendJSON('/api/live/code-presence', 'POST', { ...next, version: liveVersion[next.blockId] ?? 0 })
  } catch {
    // Another position can be sent as soon as the classroom is reachable again.
  } finally {
    sendingPresence = false
    scheduleTeachingPresence()
  }
}

function onTeachingChange(block: Block, changes: CodeChange[], value: string) {
  if (!publishedBlocks.value.has(block.id) || publishing.value) return
  if (pendingPresence?.blockId === block.id && pendingPresence.presence) pendingPresence = undefined
  liveCode[block.id] = value
  const existing = liveQueues.get(block.id)
  if (existing) {
    existing.push(changes)
    return
  }
  const queue = [changes]
  liveQueues.set(block.id, queue)
  void drainTeachingQueue(block.id, queue, state.revision)
}

async function drainTeachingQueue(blockID: string, queue: CodeChange[][], revision: number) {
  const active = () => liveQueues.get(blockID) === queue
  try {
    while (queue.length && active()) {
      const changes = queue.shift()
      const res = await sendJSON<{ version: number }>('/api/live/code', 'POST', {
        blockId: blockID,
        revision,
        baseVersion: liveVersion[blockID] ?? 0,
        changes,
      })
      if (active()) liveVersion[blockID] = res.version
    }
  } catch (err) {
    if (!active()) return
    status.value = `教学演示同步失败：${(err as Error).message}`
    try {
      const current = await getJSON<StatePayload>('/api/state')
      if (active() && current.lessonId === state.lessonId && current.revision === revision) {
        const code = current.liveCode?.[blockID]
        if (code === undefined) delete liveCode[blockID]
        else liveCode[blockID] = code
        liveVersion[blockID] = current.liveCodeVersion?.[blockID] ?? 0
      }
    } catch {
      // Keep the last local value so the teacher can copy it or apply it to the draft.
    }
  } finally {
    if (active()) liveQueues.delete(blockID)
    scheduleTeachingPresence()
  }
}

function applyTeachingToDraft(block: Block) {
  recordHistory()
  block.code = teachingCode(block)
  markDirty()
  status.value = '已应用到备课草稿（尚未保存或发布）'
}

function blockLabel(kind: string): string {
  return (
    {
      text: '文本',
      code: '代码',
      table: '表格',
      image: '图片',
    }[kind] ?? kind
  )
}

const students = ref<RosterStudent[]>([])
const classroomRevision = ref(0)
let rosterTimer: number | undefined

async function loadRoster() {
  try {
    const res = await getJSON<{ ok: boolean; revision: number; students: RosterStudent[] }>('/api/roster')
    students.value = res.students
    classroomRevision.value = res.revision
  } catch {
    // Keep the last successful roster during transient failures.
  }
}

function capabilityText(row: RosterStudent): string {
  if (!row.capability) return '未上报'
  if (!row.capability.reachable) return 'Jupyter 未连接'
  if (!row.capability.pythonAvailable) return '缺 python3 内核'
  return '就绪'
}

function capabilityClass(row: RosterStudent): string {
  if (!row.capability) return 'cap-none'
  if (!row.capability.reachable) return 'cap-bad'
  if (!row.capability.pythonAvailable) return 'cap-warn'
  return 'cap-ok'
}

function receptionText(row: RosterStudent): string {
  if (!row.online) return '离线'
  if (!classroomRevision.value) return '等待发布'
  if (!row.reception) return '尚未确认收到课件'
  return row.reception.revision === classroomRevision.value
    ? `已收到 v${row.reception.revision}`
    : `已收到 v${row.reception.revision}，等待 v${classroomRevision.value}`
}

function formatReportTime(value: string): string {
  return new Date(value).toLocaleTimeString()
}

let closingAfterConfirmation = false

function onBeforeUnload(event: BeforeUnloadEvent) {
  commitActiveEdit()
  if (closingAfterConfirmation || !dirty.value) return
  event.preventDefault()
  event.returnValue = ''
}

function onGlobalKeydown(event: KeyboardEvent) {
  const mod = event.metaKey || event.ctrlKey
  if (!mod) return
  const target = event.target as HTMLElement | null
  const editingField = target?.closest(
    'input, textarea, select, [contenteditable="true"], .cm-editor',
  )
  if (event.key.toLowerCase() === 's') {
    event.preventDefault()
    void save()
    return
  }
  if (event.key.toLowerCase() === 'z' && !editingField) {
    event.preventDefault()
    if (event.shiftKey) redo()
    else undo()
  }
}

async function windowAction(action: WindowAction) {
  if (!hasWindowControls) return
  if (action === 'close' && !confirmDiscardDraft()) {
    return
  }
  try {
    closingAfterConfirmation = action === 'close'
    await nativeWindow.__daduWin?.(action)
    if (action === 'toggle') windowMaximized.value = !windowMaximized.value
  } catch (err) {
    status.value = `窗口操作失败：${(err as Error).message}`
  } finally {
    closingAfterConfirmation = false
  }
}

const executionStartup = new AbortController()

onMounted(() => {
  void monitorExecutionStartup(executionStartup.signal)
  void load()
  void loadRoster()
  rosterTimer = window.setInterval(() => void loadRoster(), 5000)
  window.addEventListener('keydown', onGlobalKeydown)
  window.addEventListener('beforeunload', onBeforeUnload)
})

onBeforeUnmount(() => {
  executionStartup.abort()
  if (rosterTimer !== undefined) window.clearInterval(rosterTimer)
  window.removeEventListener('keydown', onGlobalKeydown)
  window.removeEventListener('beforeunload', onBeforeUnload)
})
</script>

<template>
  <div class="app-shell">
    <input
      ref="openFileInput"
      type="file"
      accept=".dadu,application/octet-stream"
      class="visually-hidden"
      @change="onOpenFile"
    />
    <input
      ref="imageInput"
      type="file"
      accept="image/*"
      class="visually-hidden"
      @change="onImagePicked"
    />

    <header class="app-topbar">
      <div class="topbar-group topbar-identity">
        <div class="brand-mark" aria-hidden="true">d</div>
        <strong class="brand-name">dadu</strong>
        <span class="brand-role">教师端</span>
        <span v-if="fileName" class="file-chip" :title="state.path">{{ fileName }}</span>
      </div>

      <div class="topbar-group topbar-history">
        <button
          class="app-btn icon-only"
          :disabled="undoStack.length === 0"
          title="撤销（⌘/Ctrl+Z）"
          @click="undo"
        >
          ↶
        </button>
        <button
          class="app-btn icon-only"
          :disabled="redoStack.length === 0"
          title="重做（⇧⌘/Ctrl+Z）"
          @click="redo"
        >
          ↷
        </button>
      </div>

      <div class="topbar-group topbar-mode">
        <button class="mobile-pane-btn" title="教学段落" @click="outlineOpen = true">段落</button>
        <div class="mode-switch" role="tablist" aria-label="编辑与授课模式">
          <button :class="{ active: editMode }" @click="setMode('edit')">编辑</button>
          <button :class="{ active: !editMode }" @click="setMode('teach')">授课</button>
        </div>
        <button class="mobile-pane-btn" title="内容属性" @click="inspectorOpen = true">属性</button>
      </div>

      <div class="topbar-group topbar-actions">
        <button class="app-btn desktop-only" title="新建课程" :disabled="busy" @click="newLesson">
          <span class="btn-label">新建</span>
        </button>
        <button class="app-btn desktop-only" title="打开 .dadu" :disabled="busy" @click="openLesson">
          <span class="btn-label">打开</span>
        </button>
        <button class="app-btn desktop-only" title="导出副本" :disabled="busy" @click="saveAs">
          <span class="btn-label">另存</span>
        </button>
        <button class="app-btn save-action" title="保存草稿（⌘/Ctrl+S）" :disabled="busy" @click="save">
          <span class="btn-label">保存</span>
        </button>
        <button class="app-btn primary" :disabled="busy" @click="publish">
          {{ publishing ? '发布中…' : '发布' }}
        </button>
      </div>

      <div v-if="hasWindowControls" class="window-controls" aria-label="窗口控制">
        <button
          class="window-control"
          title="最小化"
          aria-label="最小化"
          @click="windowAction('minimize')"
        >
          <span aria-hidden="true">−</span>
        </button>
        <button
          class="window-control"
          :title="windowMaximized ? '还原' : '最大化'"
          :aria-label="windowMaximized ? '还原' : '最大化'"
          @click="windowAction('toggle')"
        >
          <span v-if="windowMaximized" class="restore-icon" aria-hidden="true"></span>
          <span v-else class="maximize-icon" aria-hidden="true"></span>
        </button>
        <button
          class="window-control window-close"
          title="退出"
          aria-label="退出 dadu"
          @click="windowAction('close')"
        >
          <span aria-hidden="true">×</span>
        </button>
      </div>
    </header>

    <button
      v-if="outlineOpen || inspectorOpen"
      class="panel-scrim"
      aria-label="关闭侧栏"
      @click="outlineOpen = false; inspectorOpen = false"
    ></button>

    <div class="workspace" :inert="fileBusy">
      <aside class="outline-panel" :class="{ 'is-open': outlineOpen }">
        <div class="panel-heading">
          <div>
            <span class="eyebrow">课程结构</span>
            <h2>教学段落</h2>
          </div>
          <button class="app-btn compact" @click="addSection">＋ 段落</button>
        </div>

        <div class="outline-list">
          <div
            v-for="item in toc"
            :key="doc.sections[item.index].id"
            class="outline-item"
            :class="{ active: item.index === activeIndex, 'drag-over': dragOver === item.index }"
            draggable="true"
            @click="selectSection(item.index)"
            @dragstart="onDragStart(item.index, $event)"
            @dragover="onDragOver(item.index, $event)"
            @dragleave="dragOver = null"
            @drop.prevent="onDrop(item.index)"
            @dragend="onDragEnd"
          >
            <span class="outline-index">{{ String(item.index + 1).padStart(2, '0') }}</span>
            <div class="outline-copy">
              <div class="outline-title">{{ item.title || '未命名段落' }}</div>
              <div class="outline-preview">{{ item.preview || '空段落' }}</div>
              <div class="outline-meta">{{ item.count }} 个内容块</div>
            </div>
            <div class="outline-tools">
              <button title="上移" :disabled="item.index === 0" @click.stop="moveSection(item.index, -1)">
                ↑
              </button>
              <button
                title="下移"
                :disabled="item.index === doc.sections.length - 1"
                @click.stop="moveSection(item.index, 1)"
              >
                ↓
              </button>
              <button
                title="删除"
                :disabled="doc.sections.length <= 1"
                @click.stop="removeSection(item.index)"
              >
                ×
              </button>
            </div>
          </div>
        </div>

        <button class="outline-add" @click="addSection">
          <span>＋</span>
          新建教学段落
        </button>

        <div class="outline-footer">
          <button class="class-status" @click="inspectorTab = 'students'; inspectorOpen = true">
            <span class="status-dot"></span>
            <span>{{ onlineStudents }} / {{ students.length }} 名学生在线</span>
          </button>
        </div>
      </aside>

      <main ref="canvasScroll" class="canvas-scroll">
        <article class="document-page">
          <header class="document-heading" data-classroom-pointer-anchor="heading">
            <span class="section-kicker">第 {{ activeIndex + 1 }} 段</span>
            <input
              v-if="editMode"
              class="ghost-input document-title"
              :value="doc.title"
              placeholder="课程标题"
              aria-label="课程标题"
              @input="onDocumentTitleInput"
              @blur="endGroupedMutation"
            />
            <h1 v-else class="document-title-static">{{ doc.title || '未命名课程' }}</h1>
            <input
              v-if="editMode"
              class="ghost-input section-title-input"
              :value="activeSection.title"
              placeholder="段落标题"
              aria-label="教学段落标题"
              @input="onSectionTitleInput"
              @blur="endGroupedMutation"
            />
            <h2 v-else class="section-title-static">{{ activeSection.title || '未命名段落' }}</h2>
          </header>

          <p v-if="!editMode" class="teach-note">
            授课模式：页面内容按发布状态显示；代码框可直接修改并实时同步给学生。
          </p>

          <div class="block-list">
            <template v-for="(block, blockIndex) in activeSection.blocks" :key="block.id">
              <div v-if="editMode" class="block-insert">
                <span></span>
                <div class="insert-actions">
                  <button @click="addBlock('text', blockIndex)">＋ 文本</button>
                  <button @click="addBlock('code', blockIndex)">＋ 代码</button>
                  <button @click="addBlock('table', blockIndex)">＋ 表格</button>
                  <button @click="pickImage(blockIndex)">＋ 图片</button>
                </div>
                <span></span>
              </div>

              <div
                class="block-frame"
                :data-classroom-pointer-anchor="`block:${block.id}`"
                :class="{
                  'is-selected': selectedBlockId === block.id,
                  'is-editing': editingBlockId === block.id,
                }"
                @click="selectBlock(block.id)"
              >
                <BlockView
                  :ref="(element) => setBlockViewRef(block.id, element)"
                  :block="block"
                  :editable="editMode"
                  :selected="selectedBlockId === block.id"
                  :editing="editingBlockId === block.id"
                  @select="selectBlock(block.id)"
                  @begin-edit="beginBlockEdit(block.id)"
                  @commit-text="(html) => commitText(block, html)"
                  @update-cell="(row, column, value) => updateCell(block, row, column, value)"
                  @update-caption="(value) => updateCaption(block, value)"
                  @dirty="markDirty"
                  @paste-image="(file) => onPasteImage(block, file)"
                >
                  <template #code>
                    <div class="code-block-shell" @click.stop="selectBlock(block.id)">
                      <div v-if="!editMode" class="teaching-code-head">
                        <span class="language-chip">{{ block.language || 'code' }}</span>
                        <span class="teaching-hint">
                          {{ publishedBlocks.has(block.id) ? '实时同步给学生' : '发布后可同步演示' }}
                        </span>
                        <button v-if="publishedBlocks.has(block.id)" class="inline-action" @click="applyTeachingToDraft(block)">
                          应用到备课
                        </button>
                      </div>
                      <CodeMirrorEditor
                        :value="editMode ? block.code ?? '' : teachingCode(block)"
                        :language="block.language"
                        :editable="editMode || (publishedBlocks.has(block.id) && !publishing)"
                        :share-presence="!editMode && publishedBlocks.has(block.id) && !publishing"
                        :data-shared-code-pointer="!editMode && publishedBlocks.has(block.id) && !publishing ? '' : undefined"
                        min-height="180px"
                        :aria-label="editMode ? '备课代码编辑器' : '教学演示代码编辑器'"
                        @change="
                          (changes, value) =>
                            editMode
                              ? onBlockCodeChange(block, changes, value)
                              : onTeachingChange(block, changes, value)
                        "
                        @focus="selectBlock(block.id)"
                        @blur="endGroupedMutation"
                        @presence="onTeachingPresence(block.id, $event)"
                      />
                      <CodeRunPanel
                        :code="editMode ? block.code ?? '' : teachingCode(block)"
                        :language="block.language ?? ''"
                      />
                    </div>
                  </template>
                </BlockView>

                <div v-if="editMode" class="block-toolbar">
                  <span class="block-type">{{ blockLabel(block.kind) }}</span>
                  <button title="上移" :disabled="blockIndex === 0" @click.stop="moveBlock(block, -1)">
                    ↑
                  </button>
                  <button
                    title="下移"
                    :disabled="blockIndex === activeSection.blocks.length - 1"
                    @click.stop="moveBlock(block, 1)"
                  >
                    ↓
                  </button>
                  <button title="复制" @click.stop="duplicateBlock(block)">⧉</button>
                  <button title="删除" @click.stop="removeBlock(block)">×</button>
                </div>
              </div>
            </template>

            <div v-if="editMode" class="block-insert block-insert-end">
              <span></span>
              <div class="insert-actions">
                <button @click="addBlock('text')">＋ 文本</button>
                <button @click="addBlock('code')">＋ 代码</button>
                <button @click="addBlock('table')">＋ 表格</button>
                <button @click="pickImage()">＋ 图片</button>
              </div>
              <span></span>
            </div>

            <div v-if="activeSection.blocks.length === 0 && editMode" class="empty-page">
              <h3>这个段落还是空的</h3>
              <p>在上方选择文本、代码、表格或图片开始编辑。</p>
            </div>
          </div>

          <nav class="section-navigation" aria-label="教学段落导航">
            <button class="app-btn" :disabled="activeIndex <= 0" @click="selectSection(activeIndex - 1)">
              ← 上一段
            </button>
            <span>{{ activeIndex + 1 }} / {{ doc.sections.length }}</span>
            <button
              class="app-btn"
              :disabled="activeIndex >= doc.sections.length - 1"
              @click="selectSection(activeIndex + 1)"
            >
              下一段 →
            </button>
          </nav>
        </article>
      </main>

      <aside class="inspector-panel" :class="{ 'is-open': inspectorOpen }">
        <div class="inspector-tabs" role="tablist">
          <button :class="{ active: inspectorTab === 'content' }" @click="inspectorTab = 'content'">
            内容属性
          </button>
          <button :class="{ active: inspectorTab === 'students' }" @click="inspectorTab = 'students'">
            学生 <span class="tab-count">{{ students.length }}</span>
          </button>
        </div>

        <div v-if="inspectorTab === 'content'" class="inspector-body">
          <template v-if="selectedBlock">
            <div class="inspector-title-row">
              <div>
                <span class="eyebrow">当前内容块</span>
                <h2>{{ blockLabel(selectedBlock.kind) }}</h2>
              </div>
              <span class="type-chip">{{ selectedBlock.kind }}</span>
            </div>

            <section v-if="selectedBlock.kind === 'text'" class="inspector-section">
              <h3>富文本</h3>
              <p class="inspector-help">
                双击页面中的文字进入编辑，顶部会出现格式工具栏，支持标题、粗体、斜体、
                列表、引用、链接和行内代码。
              </p>
              <button class="app-btn full-width" @click="beginBlockEdit(selectedBlock.id)">
                进入文字编辑
              </button>
            </section>

            <section v-if="selectedBlock.kind === 'code'" class="inspector-section">
              <h3>代码设置</h3>
              <label class="field-label">
                语言
                <select class="field" :value="selectedBlock.language ?? 'python'" @change="setBlockLanguage(selectedBlock, $event)">
                  <option value="python">Python</option>
                  <option value="markdown">Markdown</option>
                  <option value="cpp">C++</option>
                  <option value="text">纯文本</option>
                </select>
              </label>
              <p class="inspector-help">代码在页面内直接使用 CodeMirror 编辑，Python 可在下方本机内核中运行。</p>
            </section>

            <section v-if="selectedBlock.kind === 'table'" class="inspector-section">
              <h3>表格结构</h3>
              <div class="property-grid">
                <span>行</span>
                <strong>{{ selectedBlock.rows?.length ?? 0 }}</strong>
                <span>列</span>
                <strong>{{ selectedBlock.rows?.[0]?.length ?? 0 }}</strong>
              </div>
              <div class="button-grid">
                <button class="app-btn" @click="addTableRow(selectedBlock)">＋ 行</button>
                <button class="app-btn" @click="addTableColumn(selectedBlock)">＋ 列</button>
                <button
                  class="app-btn"
                  :disabled="(selectedBlock.rows?.length ?? 0) <= 1"
                  @click="removeLastTableRow(selectedBlock)"
                >
                  − 末行
                </button>
              </div>
              <p class="inspector-help">直接点击单元格即可编辑文字。</p>
            </section>

            <section v-if="selectedBlock.kind === 'image'" class="inspector-section">
              <h3>图片</h3>
              <label class="field-label">
                替代文字
                <input
                  class="field"
                  :value="selectedBlock.alt ?? ''"
                  placeholder="描述图片内容"
                  @input="onImageAltInput(selectedBlock, $event)"
                  @blur="endGroupedMutation"
                />
              </label>
              <label class="field-label">
                图片说明
                <input
                  class="field"
                  :value="selectedBlock.caption ?? ''"
                  placeholder="显示在图片下方"
                  @input="onImageCaptionInput(selectedBlock, $event)"
                  @blur="endGroupedMutation"
                />
              </label>
              <button class="app-btn full-width" @click="pickImage(selectedBlockIndex, selectedBlock.id)">
                替换图片
              </button>
            </section>

            <section class="inspector-section">
              <h3>内容块操作</h3>
              <div class="button-grid">
                <button class="app-btn" @click="duplicateBlock(selectedBlock)">复制</button>
                <button
                  class="app-btn"
                  :disabled="selectedBlockIndex <= 0"
                  @click="moveBlock(selectedBlock, -1)"
                >
                  上移
                </button>
                <button
                  class="app-btn"
                  :disabled="selectedBlockIndex >= activeSection.blocks.length - 1"
                  @click="moveBlock(selectedBlock, 1)"
                >
                  下移
                </button>
                <button class="app-btn danger" @click="removeBlock(selectedBlock)">删除</button>
              </div>
            </section>
          </template>

          <template v-else>
            <div class="inspector-empty">
              <div class="empty-mark">Aa</div>
              <h2>选择内容进行编辑</h2>
              <p>点击页面中的文本、代码、表格或图片，可在这里调整当前内容块。</p>
            </div>
            <section class="inspector-section">
              <h3>当前段落</h3>
              <div class="property-grid">
                <span>内容块</span>
                <strong>{{ activeSection.blocks.length }}</strong>
                <span>位置</span>
                <strong>{{ activeIndex + 1 }} / {{ doc.sections.length }}</strong>
              </div>
              <button class="app-btn full-width" @click="addBlock('text')">在段尾添加文本</button>
            </section>
          </template>
        </div>

        <div v-else class="inspector-body">
          <div class="inspector-title-row">
            <div>
              <span class="eyebrow">课堂设备</span>
              <h2>学生机</h2>
            </div>
            <button class="app-btn compact" @click="loadRoster">刷新</button>
          </div>
          <div class="roster-summary">
            <strong>{{ onlineStudents }}</strong>
            <span>在线 / 共 {{ students.length }} 台</span>
          </div>
          <div class="roster-list">
            <div v-for="row in students" :key="row.ip" class="roster-row">
              <span
                class="roster-dot"
                :class="{ online: row.online }"
                :title="row.online ? '在线' : '离线'"
              ></span>
              <div class="roster-details">
                <strong :title="row.ip">{{ row.name || row.ip }}</strong>
                <span>{{ receptionText(row) }}</span>
                <span v-if="row.capability">Python 环境上报于 {{ formatReportTime(row.capability.updatedAt) }}</span>
                <span v-if="row.capability?.probeError">{{ row.capability.probeError }}</span>
              </div>
              <span class="roster-cap" :class="capabilityClass(row)">{{ capabilityText(row) }}</span>
            </div>
          </div>
          <p v-if="students.length === 0" class="inspector-help">暂无学生机记录。</p>
        </div>
      </aside>
    </div>

    <footer class="app-statusbar">
      <span class="status-message">{{ status }}</span>
      <span class="status-spacer"></span>
      <span :class="{ warning: dirty }">{{ saveStateText }}</span>
      <span class="status-separator"></span>
      <span>{{ publishStateText }}</span>
      <span class="status-separator"></span>
      <span>{{ onlineStudents }} 人在线</span>
    </footer>
  </div>
</template>
