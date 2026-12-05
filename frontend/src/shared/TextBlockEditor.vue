<script setup lang="ts">
import { EditorContent, useEditor } from '@tiptap/vue-3'
import Link from '@tiptap/extension-link'
import Placeholder from '@tiptap/extension-placeholder'
import StarterKit from '@tiptap/starter-kit'
import Underline from '@tiptap/extension-underline'
import { ref, watch } from 'vue'
import { safeWebURL } from './inlineEditing'

const props = defineProps<{ html: string }>()
const emit = defineEmits<{
  (e: 'update', html: string): void
  (e: 'blur'): void
  (e: 'paste-image', file: File): void
}>()

const tick = ref(0)
let lastEmitted = ''
const headingLevels = [1, 2, 3] as const

const extensions = [
  StarterKit.configure({
    heading: { levels: [1, 2, 3] },
  }),
  Underline,
  Placeholder.configure({ placeholder: '输入内容…' }),
  Link.configure({
    openOnClick: false,
    autolink: true,
    defaultProtocol: 'https',
    HTMLAttributes: { rel: 'noopener noreferrer', target: '_blank' },
  }),
]

function active(name: string, attrs?: Record<string, unknown>): boolean {
  void tick.value
  return editor.value?.isActive(name, attrs) ?? false
}

const editor = useEditor({
  extensions,
  content: props.html || '<p></p>',
  autofocus: 'end',
  editorProps: {
    handlePaste: (_view, event) => {
      const image = Array.from(event.clipboardData?.files ?? []).find((file) =>
        file.type.startsWith('image/'),
      )
      if (image) {
        event.preventDefault()
        emit('paste-image', image)
        return true
      }
      return false
    },
  },
  onUpdate: () => {
    const instance = editor.value
    if (!instance) return
    const html = instance.getHTML()
    if (html === lastEmitted) return
    lastEmitted = html
    emit('update', html)
  },
  onBlur: () => emit('blur'),
  onTransaction: () => {
    tick.value++
  },
})

lastEmitted = editor.value?.getHTML() ?? ''

watch(
  () => props.html,
  (next) => {
    const instance = editor.value
    if (!instance) return
    if (instance.getHTML() === next) return
    instance.commands.setContent(next || '<p></p>', false)
    lastEmitted = instance.getHTML()
  },
)

function addLink() {
  const instance = editor.value
  if (!instance) return
  const previous = instance.getAttributes('link').href as string | undefined
  const value = window.prompt('链接地址（仅支持 http / https）', previous ?? 'https://')
  if (value === null) return
  const trimmed = value.trim()
  if (!trimmed) {
    instance.chain().focus().unsetLink().run()
    return
  }
  const href = safeWebURL(trimmed)
  if (!href) {
    window.alert('请输入有效的 http 或 https 地址。')
    return
  }
  instance.chain().focus().extendMarkRange('link').setLink({ href }).run()
}
</script>

<template>
  <div class="tiptap-wrap">
    <div v-if="editor" class="tiptap-toolbar" role="toolbar" aria-label="文本格式工具栏">
      <button
        type="button"
        :class="{ 'is-on': active('paragraph') }"
        title="正文"
        @click="editor.chain().focus().setParagraph().run()"
      >
        正文
      </button>
      <button
        v-for="level in headingLevels"
        :key="level"
        type="button"
        :class="{ 'is-on': active('heading', { level }) }"
        :title="`标题 ${level}`"
        @click="editor.chain().focus().toggleHeading({ level }).run()"
      >
        H{{ level }}
      </button>
      <span class="tiptap-sep"></span>
      <button
        type="button"
        :class="{ 'is-on': active('bold') }"
        title="粗体"
        @click="editor.chain().focus().toggleBold().run()"
      >
        <strong>B</strong>
      </button>
      <button
        type="button"
        class="tiptap-italic"
        :class="{ 'is-on': active('italic') }"
        title="斜体"
        @click="editor.chain().focus().toggleItalic().run()"
      >
        I
      </button>
      <button
        type="button"
        class="tiptap-underline"
        :class="{ 'is-on': active('underline') }"
        title="下划线"
        @click="editor.chain().focus().toggleUnderline().run()"
      >
        U
      </button>
      <button
        type="button"
        class="tiptap-strike"
        :class="{ 'is-on': active('strike') }"
        title="删除线"
        @click="editor.chain().focus().toggleStrike().run()"
      >
        S
      </button>
      <span class="tiptap-sep"></span>
      <button
        type="button"
        :class="{ 'is-on': active('bulletList') }"
        title="无序列表"
        @click="editor.chain().focus().toggleBulletList().run()"
      >
        • 列表
      </button>
      <button
        type="button"
        :class="{ 'is-on': active('orderedList') }"
        title="有序列表"
        @click="editor.chain().focus().toggleOrderedList().run()"
      >
        1. 列表
      </button>
      <button
        type="button"
        :class="{ 'is-on': active('blockquote') }"
        title="引用"
        @click="editor.chain().focus().toggleBlockquote().run()"
      >
        引用
      </button>
      <button
        type="button"
        :class="{ 'is-on': active('code') }"
        title="行内代码"
        @click="editor.chain().focus().toggleCode().run()"
      >
        &lt;/&gt;
      </button>
      <button
        type="button"
        :class="{ 'is-on': active('link') }"
        title="添加链接"
        @click="addLink"
      >
        链接
      </button>
      <span class="tiptap-sep"></span>
      <button
        type="button"
        :disabled="!editor.can().undo()"
        title="撤销"
        @click="editor.chain().focus().undo().run()"
      >
        ↶
      </button>
      <button
        type="button"
        :disabled="!editor.can().redo()"
        title="重做"
        @click="editor.chain().focus().redo().run()"
      >
        ↷
      </button>
    </div>

    <EditorContent
      v-if="editor"
      :editor="editor"
      class="tiptap-editor rich-text is-editing"
    />
  </div>
</template>

<style scoped>
.tiptap-wrap {
  min-width: 0;
}

.tiptap-toolbar {
  position: sticky;
  top: 0;
  z-index: 20;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 2px;
  margin-bottom: 7px;
  padding: 5px;
  background: #f8fafc;
  border: 1px solid var(--line);
  border-radius: 8px;
}

.tiptap-toolbar button {
  min-height: 27px;
  padding: 0 7px;
  color: var(--ink-2);
  background: transparent;
  border: 0;
  border-radius: 6px;
  cursor: pointer;
  font-size: 12px;
  line-height: 1;
}

.tiptap-toolbar button:hover {
  color: var(--ink);
  background: var(--chrome);
}

.tiptap-toolbar button.is-on {
  color: #fff;
  background: var(--accent);
}

.tiptap-toolbar button:disabled {
  opacity: 0.35;
  cursor: default;
}

.tiptap-italic {
  font-style: italic;
}

.tiptap-underline {
  text-decoration: underline;
}

.tiptap-strike {
  text-decoration: line-through;
}

.tiptap-sep {
  width: 1px;
  height: 18px;
  margin: 0 4px;
  background: var(--line);
}

.tiptap-editor {
  padding: 8px 10px;
  border: 1px solid var(--line);
  border-radius: 7px;
}

.tiptap-editor :deep(.ProseMirror) {
  outline: none;
  min-height: 1.6em;
}

.tiptap-editor :deep(.ProseMirror p.is-editor-empty:first-child::before) {
  content: attr(data-placeholder);
  float: left;
  height: 0;
  color: #9aa7b6;
  pointer-events: none;
}
</style>
