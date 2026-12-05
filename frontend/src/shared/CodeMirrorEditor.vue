<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { basicSetup } from 'codemirror'
import { Annotation, Compartment, EditorSelection, EditorState, Prec, StateEffect, StateField, Transaction, type Extension } from '@codemirror/state'
import { EditorView, keymap, layer, RectangleMarker } from '@codemirror/view'
import { indentWithTab } from '@codemirror/commands'
import { python } from '@codemirror/lang-python'
import { markdown } from '@codemirror/lang-markdown'
import { cpp } from '@codemirror/lang-cpp'
import { oneDark } from '@codemirror/theme-one-dark'
import { diffCode, type CodeChange } from './codeChanges'
import type { CodePresence } from './codePresence'
import { normalizeCode } from './codeDrafts'

const props = withDefaults(
  defineProps<{
    value: string
    language?: string
    editable?: boolean
    incrementalUpdates?: boolean
    minHeight?: string
    ariaLabel?: string
    sharePresence?: boolean
    teacherPresence?: CodePresence | null
  }>(),
  {
    language: 'text',
    editable: true,
    minHeight: '200px',
    ariaLabel: '代码编辑器',
  },
)

const emit = defineEmits<{
  (e: 'change', changes: CodeChange[], value: string): void
  (e: 'focus'): void
  (e: 'blur'): void
  (e: 'presence', presence: CodePresence | null): void
}>()

const host = ref<HTMLElement | null>(null)
let view: EditorView | null = null

defineExpose({ currentCode: () => view?.state.doc.toString() ?? props.value })

const remoteAnnotation = Annotation.define<boolean>()
const editableCompartment = new Compartment()
const languageCompartment = new Compartment()
const setTeacherPresence = StateEffect.define<CodePresence | null>()
const teacherPresenceField = StateField.define<CodePresence | null>({
  create: () => props.teacherPresence ?? null,
  update(value, transaction) {
    for (const effect of transaction.effects) {
      if (effect.is(setTeacherPresence)) return effect.value
    }
    return transaction.docChanged ? null : value
  },
})

let mouse: { x: number; y: number } | null = null
let clickTime: number | undefined
let presenceFrame: number | undefined

function schedulePresence() {
  if (!props.sharePresence || presenceFrame !== undefined) return
  presenceFrame = requestAnimationFrame(() => {
    presenceFrame = undefined
    if (!view || !props.sharePresence) return
    const position = mouse && view.posAtCoords(mouse, false)
    const coords = position === null ? null : view.coordsAtPos(position)
    const pointer = mouse && position !== null && coords
      ? {
          pos: position,
          dx: (mouse.x - coords.left) / view.scaleX,
          dy: (mouse.y - coords.top) / view.scaleY,
          click: clickTime !== undefined && Date.now() - clickTime < 450 ? clickTime : undefined,
        }
      : null
    const { anchor, head } = view.state.selection.main
    const selection = view.hasFocus ? { anchor, head } : null
    emit('presence', pointer || selection ? { pointer, selection } : null)
  })
}

function movePointer(event: PointerEvent) {
  if (!props.sharePresence) return
  mouse = { x: event.clientX, y: event.clientY }
  schedulePresence()
}

function leavePointer() {
  mouse = null
  clickTime = undefined
  schedulePresence()
}

function clickPointer(event: PointerEvent) {
  if (!props.sharePresence || event.button !== 0) return
  clickTime = Date.now()
  movePointer(event)
}

class ClickMarker extends RectangleMarker {
  constructor(left: number, top: number, private click: number) {
    super('cm-teacher-click', left - 11, top - 11, 22, 22)
  }

  eq(previous: RectangleMarker) {
    return previous instanceof ClickMarker && previous.click === this.click && super.eq(previous)
  }

  update(element: HTMLElement, previous: RectangleMarker) {
    return previous instanceof ClickMarker && previous.click === this.click && super.update(element, previous)
  }
}

function presenceLayer() {
  return layer({
    above: true,
    class: 'cm-teacher-presence',
    update: (update) => update.startState.field(teacherPresenceField) !== update.state.field(teacherPresenceField),
    markers(editor) {
      const presence = editor.state.field(teacherPresenceField)
      if (!presence) return []
      const markers: RectangleMarker[] = []
      const { pointer, selection } = presence
      if (selection) {
        const range = EditorSelection.range(selection.anchor, selection.head)
        if (!range.empty) markers.push(...RectangleMarker.forRange(editor, 'cm-teacher-selection', range))
        markers.push(...RectangleMarker.forRange(editor, 'cm-teacher-caret', EditorSelection.cursor(range.head)))
      }
      if (pointer) {
        const [point] = RectangleMarker.forRange(editor, '', EditorSelection.cursor(pointer.pos))
        if (point) {
          const left = point.left + pointer.dx * editor.scaleX
          const top = point.top + pointer.dy * editor.scaleY
          if (pointer.click !== undefined) markers.push(new ClickMarker(left, top, pointer.click))
          markers.push(new RectangleMarker('cm-teacher-pointer', left, top, 24, 30))
        }
      }
      return markers
    },
  })
}

function languageExtension(language: string | undefined): Extension {
  switch (language) {
    case 'python':
      return python()
    case 'markdown':
      return markdown()
    case 'cpp':
    case 'c++':
      return cpp()
    default:
      return []
  }
}

function baseExtensions(): Extension[] {
  return [
    basicSetup,
    Prec.highest(keymap.of([indentWithTab])),
    oneDark,
    EditorView.lineWrapping,
    languageCompartment.of(languageExtension(props.language)),
    editableCompartment.of([EditorView.editable.of(props.editable), EditorState.readOnly.of(!props.editable)]),
    teacherPresenceField,
    presenceLayer(),
    EditorView.contentAttributes.of({ 'aria-label': props.ariaLabel }),
    EditorView.theme({
      '&': {
        fontSize: '13px',
        borderRadius: '6px',
        overflow: 'hidden',
      },
      '.cm-scroller': {
        fontFamily: 'ui-monospace, SFMono-Regular, Consolas, monospace',
        lineHeight: '1.5',
      },
      '.cm-content': {
        minHeight: props.minHeight,
      },
    }),
    EditorView.updateListener.of((update) => {
      if (update.selectionSet || update.focusChanged || update.docChanged) schedulePresence()
      if (!update.docChanged) return
      if (update.transactions.some((tr) => tr.annotation(remoteAnnotation))) return
      const changes: CodeChange[] = []
      update.changes.iterChanges((fromA, toA, _fromB, _toB, inserted) => {
        changes.push({ from: fromA, to: toA, insert: inserted.toString() })
      })
      if (changes.length > 0) {
        emit('change', changes, update.state.doc.toString())
      }
    }),
    EditorView.domEventHandlers({
      focus: () => emit('focus'),
      blur: () => emit('blur'),
    }),
  ]
}

onMounted(() => {
  if (!host.value) return
  view = new EditorView({
    state: EditorState.create({
      doc: props.value,
      extensions: baseExtensions(),
    }),
    parent: host.value,
  })
})

onBeforeUnmount(() => {
  if (presenceFrame !== undefined) cancelAnimationFrame(presenceFrame)
  if (props.sharePresence) emit('presence', null)
  view?.destroy()
  view = null
})

watch(
  () => [props.value, props.teacherPresence] as const,
  ([source, presence]) => {
    if (!view) return
    const value = normalizeCode(source)
    const current = view.state.doc.toString()
    if (current === value && view.state.field(teacherPresenceField) === (presence ?? null)) return
    view.dispatch({
      changes: current === value ? undefined : props.incrementalUpdates
        ? diffCode(current, value)
        : { from: 0, to: current.length, insert: value },
      effects: setTeacherPresence.of(presence ?? null),
      annotations: props.incrementalUpdates
        ? [remoteAnnotation.of(true), Transaction.addToHistory.of(false)]
        : remoteAnnotation.of(true),
    })
  },
)

watch(() => props.sharePresence, (enabled) => {
  if (enabled) schedulePresence()
  else {
    mouse = null
    clickTime = undefined
    emit('presence', null)
  }
})

watch(
  () => props.editable,
  (editable) => {
    view?.dispatch({
      effects: editableCompartment.reconfigure([EditorView.editable.of(editable), EditorState.readOnly.of(!editable)]),
    })
  },
)

watch(
  () => props.language,
  (language) => {
    view?.dispatch({
      effects: languageCompartment.reconfigure(languageExtension(language)),
    })
  },
)

</script>

<template>
  <div
    ref="host"
    class="cm-host"
    @pointermove="movePointer"
    @pointerleave="leavePointer"
    @pointerdown="clickPointer"
  ></div>
</template>

<style>
.cm-teacher-selection {
  background: rgb(255 202 87 / 32%);
}

.cm-teacher-caret {
  width: 4px;
  border-radius: 2px;
  background: #ffca57;
  box-shadow: 0 0 0 1px #222730;
}

.cm-teacher-pointer {
  filter: drop-shadow(0 1px 2px #111);
}

.cm-teacher-pointer::before,
.cm-teacher-pointer::after {
  position: absolute;
  inset: 0;
  content: '';
  clip-path: polygon(0 0, 100% 56%, 63% 61%, 79% 92%, 56% 100%, 39% 68%, 13% 96%);
  background: #392600;
}

.cm-teacher-pointer::after {
  background: #ffca57;
  transform: scale(.82);
  transform-origin: 40% 45%;
}

.cm-teacher-click {
  border: 2px solid #ffca57;
  border-radius: 50%;
  box-sizing: border-box;
  animation: cm-teacher-click 450ms ease-out both;
}

@keyframes cm-teacher-click {
  from { opacity: 1; transform: scale(.5); }
  to { opacity: 0; transform: scale(1.65); }
}
</style>
