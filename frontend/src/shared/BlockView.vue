<script setup lang="ts">
import { computed, defineAsyncComponent, ref } from 'vue'
import type { Block } from './model'
import { normalizeEditedHTML } from './inlineEditing'
import { sanitizeHTML, sanitizeInline } from './sanitize'

const TextBlockEditor = defineAsyncComponent(() => import('./TextBlockEditor.vue'))

const props = withDefaults(
  defineProps<{
    block: Block
    assetVersion?: string
    editable?: boolean
    selected?: boolean
    editing?: boolean
  }>(),
  {
    editable: false,
    selected: false,
    editing: false,
  },
)

const emit = defineEmits<{
  (event: 'select'): void
  (event: 'begin-edit'): void
  (event: 'commit-text', html: string): void
  (event: 'update-cell', row: number, column: number, value: string): void
  (event: 'update-caption', value: string): void
  (event: 'dirty'): void
  (event: 'paste-image', file: File): void
}>()

const assetURL = computed(() => {
  const path = `/api/assets/${encodeURIComponent(props.block.assetId ?? '')}`
  return props.assetVersion ? `${path}?classroom=${encodeURIComponent(props.assetVersion)}` : path
})

const safeText = computed(() => sanitizeHTML(props.block.html ?? ''))
const safeCaption = computed(() => sanitizeInline(props.block.caption ?? ''))
const textHTML = ref(props.block.html ?? '')

function emitDirty() {
  emit('dirty')
}

function onTextClick() {
  emit('select')
  if (props.editable && props.selected && !props.editing) {
    emit('begin-edit')
  }
}

function onTextDoubleClick() {
  emit('select')
  if (props.editable) emit('begin-edit')
}

function onTextUpdate(html: string) {
  textHTML.value = html
  emitDirty()
}

function onTextBlur() {
  emit('commit-text', normalizeEditedHTML(textHTML.value))
}

function onCellBlur(event: FocusEvent, row: number, column: number) {
  const target = event.currentTarget as HTMLElement
  const value = sanitizeInline(target.innerHTML)
  if (value !== String(props.block.rows?.[row]?.[column] ?? '')) {
    emit('update-cell', row, column, value)
  }
}

function onCellPaste(event: ClipboardEvent) {
  const text = event.clipboardData?.getData('text/plain')
  if (text === undefined) return
  event.preventDefault()
  const html = text
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/\r?\n/g, '<br>')
  document.execCommand('insertHTML', false, html)
  emitDirty()
}

function onCellKeydown(event: KeyboardEvent) {
  if (event.key === 'Enter' && !event.shiftKey) {
    event.preventDefault()
    ;(event.currentTarget as HTMLElement).blur()
  }
}

function commitCaption(event: FocusEvent) {
  const target = event.currentTarget as HTMLElement
  const value = sanitizeInline(target.innerHTML)
  if (value !== (props.block.caption ?? '')) emit('update-caption', value)
}

function commit() {
  if (props.editing && props.block.kind === 'text') {
    onTextBlur()
  }
}

defineExpose({ commit })
</script>

<template>
  <div
    v-if="block.kind === 'text'"
    class="block-content block-text"
    @click.stop="onTextClick"
    @dblclick.stop="onTextDoubleClick"
  >
    <TextBlockEditor
      v-if="editable && editing"
      :html="block.html ?? ''"
      @update="onTextUpdate"
      @blur="onTextBlur"
      @paste-image="(file) => emit('paste-image', file)"
    />
    <div v-else class="rich-text" v-html="safeText"></div>
  </div>

  <div v-else-if="block.kind === 'code'" class="block-content block-code">
    <slot name="code" :block="block"></slot>
  </div>

  <div v-else-if="block.kind === 'table'" class="block-content block-table" @click.stop="emit('select')">
    <div class="document-table-wrap">
      <table class="document-table">
        <tbody>
          <tr v-for="(row, rowIndex) in block.rows ?? []" :key="rowIndex">
            <td
              v-for="(cell, columnIndex) in row"
              :key="columnIndex"
              :contenteditable="editable ? 'true' : 'false'"
              :data-placeholder="editable ? '输入单元格' : ''"
              @focus="emit('select')"
              @input="emitDirty"
              @blur="onCellBlur($event, rowIndex, columnIndex)"
              @paste="onCellPaste"
              @keydown="onCellKeydown"
              v-html="sanitizeInline(String(cell ?? ''))"
            ></td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>

  <figure
    v-else-if="block.kind === 'image'"
    class="block-content block-image"
    @click.stop="emit('select')"
  >
    <img
      v-if="block.assetId"
      :src="assetURL"
      :alt="block.alt ?? ''"
    />
    <div v-else class="block-image-empty">图片资源不可用</div>
    <figcaption
      v-if="block.caption || editable"
      :contenteditable="editable ? 'true' : 'false'"
      :data-placeholder="editable ? '添加图片说明…' : ''"
      @focus="emit('select')"
      @input="emitDirty"
      @blur="commitCaption"
      v-html="safeCaption"
    ></figcaption>
  </figure>

  <div v-else class="block-content block-unknown">
    未知块类型：{{ block.kind }}
  </div>
</template>
