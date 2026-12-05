<script setup lang="ts">
import { computed, ref } from 'vue'
import { engineNames, executionState, replyStdin, restartKernel, runCode, stopRun } from './executionRuntime'
import type { RichOutput, RunError, RunOptions } from './local-executor/types'

const props = defineProps<{
  code: string
  readCode?: () => string
  language: string
  student?: boolean
}>()

const isPython = computed(() => props.language === 'python')
const canRestart = computed(() => executionState.kernelReady && !executionState.busy)
const activeInput = computed(() => inputRequest.value || (running.value && executionState.nativeInput
  ? { prompt: '标准输入', password: false }
  : null))

const running = ref(false)
const stdout = ref('')
const stderr = ref('')
const runError = ref<RunError | null>(null)
const executorError = ref('')
const outputs = ref<RichOutput[]>([])
const inputRequest = ref<{ prompt: string; password: boolean } | null>(null)
const stdinText = ref('')

const hasOutput = computed(
  () => stdout.value !== '' || stderr.value !== '' || runError.value !== null || outputs.value.length > 0,
)

const imageOutputs = computed(() =>
  outputs.value
    .map((output) => output.data['image/png'])
    .filter((data): data is string => typeof data === 'string' && data !== '')
    .map((data) => `data:image/png;base64,${data}`),
)

const canRun = computed(() => !executionState.busy)

const statusText = computed(() => {
  const { engine, status } = executionState
  return engine ? `${engineNames[engine]} · ${status}` : status
})

async function run() {
  if (!canRun.value) return
  running.value = true
  stdout.value = ''
  stderr.value = ''
  runError.value = null
  executorError.value = ''
  outputs.value = []
  inputRequest.value = null
  stdinText.value = ''
  try {
    const options: RunOptions = {
      onStream: (chunk, stream) => {
        if (stream === 'stdout') stdout.value += chunk
        else stderr.value += chunk
      },
      onInputRequest: (request) => {
        inputRequest.value = request
        stdinText.value = ''
      },
      onOutput: (output) => {
        outputs.value.push(output)
      },
    }
    const source = props.readCode?.() ?? props.code
    const result = await runCode(source, options)
    runError.value = result.error ?? null
  } catch (err) {
    executorError.value = err instanceof Error ? err.message : String(err)
  } finally {
    running.value = false
    inputRequest.value = null
  }
}

async function interrupt() {
  try {
    await stopRun()
  } catch (error) {
    executorError.value = error instanceof Error ? error.message : String(error)
  }
}

async function restart() {
  try {
    await restartKernel()
  } catch (error) {
    executorError.value = error instanceof Error ? error.message : String(error)
  }
}

async function submitStdin() {
  if (!activeInput.value) return
  const text = stdinText.value
  try {
    await replyStdin(text)
    inputRequest.value = null
    stdinText.value = ''
  } catch (error) {
    executorError.value = error instanceof Error ? error.message : String(error)
  }
}

function clearOutput() {
  stdout.value = ''
  stderr.value = ''
  runError.value = null
  executorError.value = ''
  outputs.value = []
}

</script>

<template>
  <div class="code-run">
    <p v-if="!isPython" class="code-run-hint">该语言暂不支持在线运行</p>
    <template v-else>
      <div class="code-run-bar">
        <button class="run-btn" :disabled="!canRun" @click="run">
          {{ running ? '运行中…' : '运行' }}
        </button>
        <button :disabled="!executionState.busy || (!student && !running)" @click="interrupt">{{ student ? '停止' : '中断' }}</button>
        <button v-if="executionState.engine === 'jupyter'" :disabled="!canRestart" @click="restart">重启内核</button>
        <button v-if="hasOutput" :disabled="running" @click="clearOutput">清除输出</button>
        <span class="code-run-status">{{ statusText }}</span>
      </div>

      <p v-if="executionState.detail" class="code-run-hint">{{ executionState.detail }}</p>

      <pre v-if="executorError" class="code-run-stderr">{{ executorError }}</pre>

      <div v-if="activeInput" class="code-run-stdin">
        <span>{{ activeInput.prompt }}</span>
        <input
          v-model="stdinText"
          :type="activeInput.password ? 'password' : 'text'"
          aria-label="程序输入"
          @keyup.enter="submitStdin"
        />
        <button @click="submitStdin">提交</button>
      </div>

      <div v-if="hasOutput" class="code-run-output">
        <pre v-if="stdout" class="code-run-stdout">{{ stdout }}</pre>
        <pre v-if="stderr" class="code-run-stderr">{{ stderr }}</pre>
        <pre v-if="runError" class="code-run-stderr">{{
          runError.traceback ?? `${runError.ename}: ${runError.evalue}`
        }}</pre>
        <img v-for="(src, index) in imageOutputs" :key="index" :src="src" alt="代码输出图片" />
      </div>
    </template>
  </div>
</template>
