<script setup lang="ts">
import { computed, ref } from 'vue'
import CodeMirrorEditor from '../shared/CodeMirrorEditor.vue'
import CodeRunPanel from '../shared/CodeRunPanel.vue'
import type { CodeChange } from '../shared/codeChanges'
import { codePresenceMapping, mapCodePresence, type CodePresence } from '../shared/codePresence'

const props = defineProps<{
  code: string
  teacherCode: string
  teacherPresence?: CodePresence | null
  language: string
  caption?: string
}>()

const editor = ref<InstanceType<typeof CodeMirrorEditor> | null>(null)
const currentCode = () => editor.value?.currentCode() ?? props.code
const presenceMapping = computed(() => codePresenceMapping(props.teacherCode, props.code))
const editorPresence = computed(() => {
  const presence = props.teacherPresence
  if (!presence || props.teacherCode === props.code) return presence
  return mapCodePresence(presence, presenceMapping.value)
})

const emit = defineEmits<{ (e: 'update', value: string): void }>()

function onChange(_changes: CodeChange[], text: string) {
  emit('update', text)
}
</script>

<template>
  <div class="student-code">
    <div class="student-code-head">
      <span class="lang">{{ language || 'code' }}</span>
      <span v-if="caption" class="caption">{{ caption }}</span>
    </div>
    <CodeMirrorEditor
      ref="editor"
      :value="code"
      :language="language"
      :teacher-presence="editorPresence"
      incremental-updates
      min-height="180px"
      aria-label="课堂代码编辑器"
      @change="onChange"
    />
    <CodeRunPanel student :code="code" :read-code="currentCode" :language="language" />
  </div>
</template>
