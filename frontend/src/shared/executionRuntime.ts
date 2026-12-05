import { reactive, readonly } from 'vue'
import { findPythonKernel } from './local-executor/capabilities'
import { createJupyterCodeRunner } from './local-executor/codeRunner'
import { createLocalStorageKernelStore } from './local-executor/kernelStore'
import { createWebSocketTransport } from './local-executor/transport'
import type { FetchLike, RunOptions, RunResult } from './local-executor/types'
import { desktopFetch, desktopSocketProtocol, desktopSocketURL, isDesktopStudent } from '../student/desktop'

const isTeacher = location.pathname === '/teacher' || location.pathname === '/'
const usesManagedExecutor = isTeacher || isDesktopStudent
const executorProtocol = isTeacher ? 'dadu.teacher' : desktopSocketProtocol
const executorFetch: FetchLike = isTeacher
  ? (url, init) => {
      const headers = new Headers(init?.headers)
      headers.set('X-Dadu-Session', 'teacher')
      return fetch(url, { ...init, headers, cache: 'no-store' })
    }
  : desktopFetch

type Engine = 'brython' | 'jupyter' | 'python'
interface DesktopStatus {
  engine: 'jupyter' | 'python'
  state: 'starting' | 'ready' | 'unavailable'
  detail?: string
  kernelId?: string
  kernels?: string[]
}

const browserStartupStatus = '正在检测执行环境'
const state = reactive({
  engine: (usesManagedExecutor ? 'jupyter' : null) as Engine | null,
  status: usesManagedExecutor ? '正在启动' : browserStartupStatus,
  detail: '',
  busy: false,
  nativeInput: false,
  kernelReady: false,
})
export const executionState = readonly(state)
export const engineNames = { brython: 'Brython', jupyter: 'Jupyter', python: '本机 Python' }
const emptyResult = (status: RunResult['status']): RunResult => ({ stdout: '', stderr: '', status })
const aborted = () => emptyResult('aborted')

let managed: ReturnType<typeof createJupyterCodeRunner> | undefined
let managedId: string | undefined
let browserRunner: ReturnType<typeof createJupyterCodeRunner> | undefined
let browserJupyterURL = ''
let browserKernelName: string | undefined
let jupyterConnectionFailed = false
let initialFetch: Promise<DesktopStatus> | undefined
interface ActiveRun {
  cancel: AbortController
  stop: () => Promise<void>
  input: (text: string) => Promise<void>
  dispatched: boolean
  stopping: boolean
}

let active: ActiveRun | undefined

async function getDesktopStatus(): Promise<DesktopStatus> {
  if (!initialFetch) {
    initialFetch = executorFetch('/desktop/status', { signal: AbortSignal.timeout(2500) }).then((res) => {
      if (!res.ok) throw new Error('无法连接桌面执行服务')
      return res.json() as Promise<DesktopStatus>
    }).finally(() => { initialFetch = undefined })
  }
  return initialFetch
}

function setDesktopStatus(status: DesktopStatus) {
  state.engine = status.engine
  if (status.state === 'starting') {
    state.status = status.engine === 'jupyter' ? '正在检测' : '正在检查'
  } else {
    state.status = status.state === 'ready' ? '就绪' : '不可用'
  }
  state.detail = status.engine === 'python' ? status.detail ?? '' : ''
  state.kernelReady = Boolean(status.kernelId)
  if (status.kernelId && status.kernelId !== managedId) {
    managedId = status.kernelId
    managed = createJupyterCodeRunner({
      baseUrl: `${location.origin}/desktop/jupyter`,
      managedKernelId: managedId,
      fetchImpl: executorFetch,
      transport: (url) => createWebSocketTransport(url, {
        protocol: executorProtocol,
        openTimeoutMs: 4000,
        onDispatch: () => { if (active) active.dispatched = true },
      }),
    })
  }
}

function startupDelay(signal: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    if (signal.aborted) return resolve()
    const timer = setTimeout(finish, 250)
    signal.addEventListener('abort', finish, { once: true })
    function finish() {
      clearTimeout(timer)
      signal.removeEventListener('abort', finish)
      resolve()
    }
  })
}

export async function monitorExecutionStartup(signal: AbortSignal) {
  if (usesManagedExecutor) return monitorDesktopStartup(signal)

  let engine: Engine = 'brython'
  try {
    const { kernelName } = await probeBrowserJupyter(signal)
    if (kernelName) engine = 'jupyter'
  } catch {
    // The browser can still run Python through Brython.
  }
  if (signal.aborted || state.busy || state.status !== browserStartupStatus) return
  state.engine = engine
  state.status = '就绪'
}

async function monitorDesktopStartup(signal: AbortSignal) {
  try {
    let status: DesktopStatus
    do {
      status = await getDesktopStatus()
      if (signal.aborted) return
      if (!state.busy && !jupyterConnectionFailed) setDesktopStatus(status)
      if (status.state !== 'starting') return
      await startupDelay(signal)
    } while (!signal.aborted)
  } catch {
    if (!signal.aborted && !state.busy) state.status = '执行服务不可用'
  }
}

export async function reportStudentExecutor() {
  if (!isDesktopStudent) return
  try {
    const status = await getDesktopStatus()
    const available = status.engine === 'jupyter' && status.state === 'ready'
    await desktopFetch('/api/capabilities', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        reachable: available,
        pythonAvailable: available,
        kernels: status.kernels ?? [],
        probeError: status.engine === 'python' ? status.detail ?? '' : '',
      }),
    })
  } catch {
    // Reporting is independent of the classroom connection and code execution.
  }
}

export async function runCode(source: string, options: RunOptions): Promise<RunResult> {
  if (active) throw new Error('已有课堂代码正在运行')
  const run: ActiveRun = {
    cancel: new AbortController(),
    stop: async () => { run.cancel.abort() },
    input: async (_text: string) => {},
    dispatched: false,
    stopping: false,
  }
  active = run
  state.busy = true
  state.nativeInput = false
  try {
    let result: RunResult
    if (!usesManagedExecutor) {
      result = await runBrowserCode(run, source, options)
    } else {
      let status = await getDesktopStatus()
      while (status.state === 'starting' && !run.cancel.signal.aborted) {
        setDesktopStatus(status)
        await startupDelay(run.cancel.signal)
        if (!run.cancel.signal.aborted) status = await getDesktopStatus()
      }
      if (run.cancel.signal.aborted) {
        state.status = '已停止'
        return aborted()
      }
      setDesktopStatus(status)
      state.status = '运行中'
      if (status.engine === 'jupyter' && managed && !jupyterConnectionFailed) {
        try {
          result = await executeJupyter(managed, run, source, options)
        } catch (error) {
          if (run.dispatched) throw error
          if (run.cancel.signal.aborted) {
            state.status = '已停止'
            return aborted()
          }
          jupyterConnectionFailed = true
          state.detail = 'Jupyter 执行通道未能连接'
          result = await runNativeCode()
        }
      } else {
        if (jupyterConnectionFailed && status.engine === 'jupyter') state.detail = 'Jupyter 执行通道未能连接'
        result = await runNativeCode()
      }
    }
    state.status = run.stopping || result.status === 'aborted' ? '已停止' :
      result.status === 'error' ? '运行出错' : '执行完成'
    return result
  } catch (error) {
    state.status = run.stopping ? '已停止' : '运行出错'
    throw error
  } finally {
    state.busy = false
    state.nativeInput = false
    active = undefined
  }

  function runNativeCode() {
    state.engine = 'python'
    state.kernelReady = false
    state.status = '正在启动 Python'
    return runNative(source, options, run.cancel.signal, (socket) => {
      run.stop = async () => {
        if (socket.readyState === WebSocket.OPEN) socket.send(JSON.stringify({ type: 'stop' }))
        else run.cancel.abort()
      }
      run.input = async (text) => {
        if (socket.readyState === WebSocket.OPEN) socket.send(JSON.stringify({ type: 'input', text }))
      }
    })
  }
}

const browserJupyterFetch: FetchLike = (url, init) => fetch(url, {
  ...init,
  credentials: 'omit',
  cache: 'no-store',
  redirect: 'error',
})

async function probeBrowserJupyter(signal: AbortSignal) {
  const config = await fetch('/api/student-config', { cache: 'no-store', signal })
  const { jupyterServer: baseUrl } = config.ok ? await config.json() as { jupyterServer?: string } : {}
  const kernelName = baseUrl ? await findPythonKernel({ baseUrl, fetchImpl: browserJupyterFetch }, signal) : null
  return { baseUrl, kernelName }
}

async function runBrowserCode(run: ActiveRun, source: string, options: RunOptions) {
  const signal = run.cancel.signal
  state.status = '正在检测本机 Jupyter'
  state.detail = ''
  try {
    const { baseUrl, kernelName } = await probeBrowserJupyter(signal)
    if (kernelName && baseUrl) {
      if (!browserRunner || browserJupyterURL !== baseUrl || browserKernelName !== kernelName) {
        browserJupyterURL = baseUrl
        browserKernelName = kernelName
        browserRunner = createJupyterCodeRunner({
          baseUrl,
          fetchImpl: browserJupyterFetch,
          kernelName,
          kernelStore: createLocalStorageKernelStore(`dadu-student-browser-kernel:${baseUrl}:${kernelName}`),
          retryOnChannelFailure: false,
          transport: (url) => createWebSocketTransport(url, {
            openTimeoutMs: 4000,
            onDispatch: () => { if (active) active.dispatched = true },
          }),
        })
      }
      state.engine = 'jupyter'
      state.kernelReady = true
      state.status = '运行中'
      return await executeJupyter(browserRunner, run, source, options)
    }
    if (baseUrl) state.detail = '配置的本机 Jupyter 没有可用的 Python 内核'
  } catch (error) {
    if (run.dispatched) throw error
    state.detail = '配置的本机 Jupyter 不可用'
  }

  if (signal.aborted) {
    state.detail = ''
    return aborted()
  }

  state.engine = 'brython'
  state.kernelReady = false
  state.status = '运行中'
  return await runBrython(source, options, signal)
}

function executeJupyter(
  runner: ReturnType<typeof createJupyterCodeRunner>, run: ActiveRun, source: string, options: RunOptions,
) {
  run.stop = async () => {
    if (run.dispatched) await runner.interrupt()
    else run.cancel.abort()
  }
  run.input = (text) => runner.replyStdin(text)
  return runner.run(source, { ...options, signal: run.cancel.signal })
}

export async function stopRun() {
  const run = active
  if (!run) return
  run.stopping = true
  state.status = '正在停止'
  await run.stop()
}

export async function restartKernel() {
  const runner = usesManagedExecutor ? managed : browserRunner
  if (state.busy || state.engine !== 'jupyter' || !runner) return
  state.busy = true
  state.status = '正在重启内核'
  try {
    await runner.restart()
    state.status = '就绪'
  } catch (error) {
    state.status = '内核重启失败'
    throw error
  } finally {
    state.busy = false
  }
}

export function replyStdin(text: string) {
  return active?.input(text)
}

function runBrython(source: string, opts: RunOptions, signal: AbortSignal): Promise<RunResult> {
  return new Promise((resolve, reject) => {
    const worker = new Worker(new URL('../student/brythonWorker.ts', import.meta.url), { type: 'module' })
    const finish = () => {
      signal.removeEventListener('abort', stop)
      worker.terminate()
    }
    const stop = () => { finish(); resolve(aborted()) }
    signal.addEventListener('abort', stop, { once: true })
    worker.onerror = (event) => {
      finish()
      reject(new Error(event.message || 'Brython 启动失败'))
    }
    worker.onmessage = ({ data }) => {
      if (data.type === 'stdout' || data.type === 'stderr') {
        if (typeof data.text === 'string') opts.onStream?.(data.text, data.type)
      } else if (data.type === 'prompt') {
        const answer = window.prompt(data.text)
        if (!signal.aborted) worker.postMessage({ type: 'prompt-reply', answer })
      } else if (data.type === 'done') {
        finish()
        resolve(data.traceback
          ? { ...emptyResult('error'), error: { ename: 'Python', evalue: '', traceback: data.traceback } }
          : emptyResult('ok'))
      }
    }
    worker.postMessage({ type: 'run', code: source })
  })
}

function runNative(
  source: string, opts: RunOptions, signal: AbortSignal, connect: (ws: WebSocket) => void,
): Promise<RunResult> {
  return new Promise((resolve, reject) => {
    const ws = new WebSocket(desktopSocketURL('/desktop/python'), executorProtocol)
    const timer = setTimeout(fail, 5000)
    const finish = () => {
      clearTimeout(timer)
      signal.removeEventListener('abort', stop)
      ws.onclose = null
      ws.onerror = null
      ws.close()
    }
    const stop = () => { finish(); resolve(aborted()) }
    function fail() {
      finish()
      reject(new Error('本机 Python 执行通道中断'))
    }
    signal.addEventListener('abort', stop, { once: true })
    connect(ws)
    ws.onerror = fail
    ws.onclose = fail
    ws.onopen = () => {
      clearTimeout(timer)
      ws.send(JSON.stringify({ type: 'run', text: source }))
    }
    ws.onmessage = ({ data }) => {
      const msg = JSON.parse(data)
      switch (msg.type) {
        case 'started':
          state.status = '运行中'
          state.nativeInput = true
          break
        case 'stdout':
        case 'stderr':
          opts.onStream?.(msg.text, msg.type)
          break
        case 'done':
          finish()
          resolve(msg.status === 'error' && msg.text
            ? { ...emptyResult('error'), error: { ename: 'Python', evalue: msg.text, traceback: msg.text } }
            : emptyResult(msg.status))
          break
      }
    }
  })
}
