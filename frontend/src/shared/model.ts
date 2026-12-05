export type BlockKind = 'text' | 'image' | 'table' | 'code' | (string & {})

export interface Block {
  id: string
  kind: BlockKind
  html?: string
  assetId?: string
  mime?: string
  alt?: string
  caption?: string
  rows?: string[][]
  language?: string
  code?: string
  [extra: string]: unknown
}

export interface Section {
  id: string
  title: string
  blocks: Block[]
}

export interface LessonDocument {
  formatVersion: number
  title: string
  sections: Section[]
}

export interface PublishPayload {
  ok: boolean
  hasPublished: boolean
  revision: number
  classroomId: string
  sequence: number
  lessonId?: string
  assetVersion?: string
  sectionIndex?: number
  liveCode?: Record<string, string>
  liveCodeVersion?: Record<string, number>
  document?: LessonDocument
}

export interface StatePayload {
  ok: boolean
  title: string
  lessonId: string
  classroomHasPublished: boolean
  publishedDocument?: LessonDocument | null
  revision: number
  hasPublished: boolean
  path: string
  sectionIndex?: number
  liveCode?: Record<string, string>
  liveCodeVersion?: Record<string, number>
  schemaVersion: number
}

export interface CapabilityReport {
  reachable: boolean
  pythonAvailable: boolean
  kernels: string[]
  probeError: string
  updatedAt: string
}

export interface RosterStudent {
  ip: string
  name: string
  online: boolean
  capability: CapabilityReport | null
  reception?: { revision: number; receivedAt: string }
}

export const FORMAT_VERSION = 1

export function newID(tag: 'sec' | 'blk'): string {
  const bytes = new Uint8Array(4)
  crypto.getRandomValues(bytes)
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
  return `${tag}_${hex}`
}

export function newSection(title = ''): Section {
  return { id: newID('sec'), title, blocks: [] }
}

export function newTextBlock(html = '<p></p>'): Block {
  return { id: newID('blk'), kind: 'text', html }
}

export function newCodeBlock(language = 'python'): Block {
  return { id: newID('blk'), kind: 'code', language, code: '' }
}

export function newTableBlock(): Block {
  return { id: newID('blk'), kind: 'table', rows: [['', ''], ['', '']] }
}

export function emptyDocument(title = '未命名课程'): LessonDocument {
  return { formatVersion: FORMAT_VERSION, title, sections: [newSection()] }
}
