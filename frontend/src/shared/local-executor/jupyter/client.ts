/**
 * 唯一知道 Jupyter REST + channels 协议**位置与传输细节**的地方。
 *
 * 对外只暴露 `createJupyterKernelRunner(deps)`，返回一个满足 `CodeRunner` 端口形状的对象。
 * 业务代码永不 import 本目录（见 ADR-0005 §4）。
 */
import { LOCAL_JUPYTER_BASE_URL } from '../endpoint'
import { createLocalStorageKernelStore, type KernelStore } from '../kernelStore'
import type { ChannelTransport, TransportFactory } from '../transport'
import {
  LocalExecutorError,
  type CodeRunnerDeps,
  type FetchLike,
  type KernelStatus,
  type RunOptions,
  type RunResult,
  type ResponseLike,
} from '../types'
import {
  applyFrame,
  buildExecuteRequest,
  buildInputReply,
  createAccumulator,
  createMsgId,
  toRunResult,
} from './protocol'

/**
 * 单次执行的超时兜底：不要无限等 idle（ADR-0006：旧项目的教训之一）。
 *
 * ★ **内置默认 10 分钟**（`10 * 60 * 1000`）；可用环境变量**覆盖**（调大或收紧）：在 `.env` 里写
 *
 *     VITE_JUPYTER_EXEC_TIMEOUT_MS=30000         # 30 秒（想收紧时）
 *
 * 改完要重启 dev server（或重新构建）。
 *
 * 为什么内置默认是 10 分钟：课堂上的 Keras 训练这类代码本来就要跑几分钟，30 秒会把它
 * **误判成超时**（还会顺手 interrupt 一把）。代价要清楚：学生写的**死循环**也要等到
 * 这个时长才会被自动中断（页面上的「中断运行」按钮仍可随时手动打断）——
 * 所以按"最长的那道题"设，别设成更久。
 */
export const DEFAULT_EXEC_TIMEOUT_MS = readExecTimeoutMs() ?? 10 * 60 * 1000

/** 读 `VITE_JUPYTER_EXEC_TIMEOUT_MS`；没配 / 不是正数 → `undefined`（用内置默认）。 */
function readExecTimeoutMs(): number | undefined {
  const raw = import.meta.env?.VITE_JUPYTER_EXEC_TIMEOUT_MS
  const value = Number(raw)
  return Number.isFinite(value) && value > 0 ? value : undefined
}
/** REST 调用的超时兜底。 */
export const DEFAULT_REST_TIMEOUT_MS = 5_000
/** 默认内核名。 */
export const DEFAULT_KERNEL_NAME = 'python3'

// ── REST ───────────────────────────────────────────────────────

export interface KernelSpecsInfo {
  kernels: string[]
  defaultKernel: string | null
  pythonKernel: string | null
}

export interface JupyterStatus {
  kernels: number
  connections: number
}

export interface JupyterRest {
  status: () => Promise<JupyterStatus>
  kernelspecs: (signal?: AbortSignal) => Promise<KernelSpecsInfo>
  kernelExists: (kernelId: string, signal?: AbortSignal) => Promise<boolean>
  /**
   * 内核的 `execution_state`（`busy` / `idle` / `starting`…）；**查不到返回 `null`**。
   *
   * 与 `kernelExists` 是同一次 GET，区别只在"要不要那个字段"。
   */
  kernelState: (kernelId: string) => Promise<string | null>
  createKernel: (name: string) => Promise<string>
  interruptKernel: (kernelId: string) => Promise<void>
  restartKernel: (kernelId: string) => Promise<void>
}

export function createJupyterRest(deps: {
  baseUrl?: string
  fetchImpl?: FetchLike
  timeoutMs?: number
}): JupyterRest {
  const baseUrl = trimSlash(deps.baseUrl ?? LOCAL_JUPYTER_BASE_URL)
  const timeoutMs = deps.timeoutMs ?? DEFAULT_REST_TIMEOUT_MS

  async function json(
    path: string,
    init: { method?: string; body?: string; signal?: AbortSignal } = {},
  ): Promise<unknown> {
    const controller = new AbortController()
    const abort = () => controller.abort()
    const timer = setTimeout(abort, timeoutMs)
    if (init.signal?.aborted) abort()
    else init.signal?.addEventListener('abort', abort, { once: true })
    try {
      let response: ResponseLike
      try {
        const fetchImpl = resolveFetch(deps.fetchImpl)
        response = await fetchImpl(`${baseUrl}${path}`, {
          method: init.method ?? 'GET',
          ...(init.body === undefined ? {} : { body: init.body, headers: { 'Content-Type': 'application/json' } }),
          signal: controller.signal,
        })
      } catch (e) {
        throw new LocalExecutorError(
          'local_jupyter_unreachable',
          `无法连接本地 Jupyter（${baseUrl}）：${e instanceof Error ? e.message : String(e)}`,
        )
      }
      if (!response.ok) {
        throw new LocalExecutorError(
          'local_jupyter_http_error',
          `${init.method ?? 'GET'} ${path} 返回 HTTP ${response.status}`,
        )
      }
      // Jupyter returns an empty HTTP 204 for interrupt and some restart responses.
      if (response.status === 204 || response.status === 205) return null
      try {
        return await response.json()
      } catch {
        return null
      }
    } finally {
      clearTimeout(timer)
      init.signal?.removeEventListener('abort', abort)
    }
  }

  /**
   * `GET /api/kernels/<id>` —— 既用于"存活吗"，也用于取 `execution_state`（B 的探活）。
   * 404 / 网络错误一律 `null`（调用方当"这个内核不可用"）。
   */
  async function fetchKernelState(kernelId: string, signal?: AbortSignal): Promise<string | null> {
    try {
      const body = asRecord(await json(`/api/kernels/${encodeURIComponent(kernelId)}`, { signal }))
      const state = body?.['execution_state']
      // 有的 Jupyter 版本不返回该字段：能查到就说明存活，按 idle 处理
      return typeof state === 'string' && state !== '' ? state : 'idle'
    } catch {
      return null
    }
  }

  return {
    async status() {
      const body = asRecord(await json('/api/status'))
      return {
        kernels: asNumber(body?.['kernels']),
        connections: asNumber(body?.['connections']),
      }
    },

    async kernelspecs(signal) {
      const body = asRecord(await json('/api/kernelspecs', { signal }))
      const specs = asRecord(body?.['kernelspecs']) ?? {}
      const kernels = Object.keys(specs).sort()
      const defaultKernel = typeof body?.default === 'string' ? body.default : null
      const pythonKernels = kernels.filter((name) => {
        const language = asRecord(asRecord(specs[name])?.spec)?.language
        return typeof language === 'string' ? language.toLowerCase() === 'python' : name === DEFAULT_KERNEL_NAME
      })
      const pythonKernel = pythonKernels.includes(DEFAULT_KERNEL_NAME) ? DEFAULT_KERNEL_NAME
        : defaultKernel && pythonKernels.includes(defaultKernel) ? defaultKernel
        : pythonKernels[0] ?? null
      return { kernels, defaultKernel, pythonKernel }
    },

    async kernelExists(kernelId, signal) {
      // 404 / 网络错误都当作"不可用"，交给 ensureKernel 重建
      return (await fetchKernelState(kernelId, signal)) !== null
    },

    async kernelState(kernelId) {
      return await fetchKernelState(kernelId)
    },

    async createKernel(name) {
      const body = asRecord(
        await json('/api/kernels', { method: 'POST', body: JSON.stringify({ name }) }),
      )
      const id = body?.['id']
      if (typeof id !== 'string' || id === '') {
        throw new LocalExecutorError('kernel_create_failed', '创建内核失败：响应中没有 kernel id')
      }
      return id
    },

    async interruptKernel(kernelId) {
      await json(`/api/kernels/${encodeURIComponent(kernelId)}/interrupt`, { method: 'POST' })
    },

    async restartKernel(kernelId) {
      await json(`/api/kernels/${encodeURIComponent(kernelId)}/restart`, { method: 'POST' })
    },
  }
}

/** channels 的 ws 地址：`http(s)://…` → `ws(s)://…`。 */
export function channelsUrl(baseUrl: string, kernelId: string): string {
  const wsBase = trimSlash(baseUrl).replace(/^http/, 'ws')
  return `${wsBase}/api/kernels/${encodeURIComponent(kernelId)}/channels`
}

// ── 内核生命周期 + 执行 ────────────────────────────────────────

/**
 * 构造一个"直连本机 Jupyter"的代码执行器。
 *
 * 内核生命周期策略（满足 ADR-0006 §6）：
 *   - 同一页面复用一个内核，id 持久化到 localStorage（key = dadu-jupyter-kernel）
 *   - 进程内缓存命中就不再发 REST，所以"第二次 run 不会新建内核"
 *   - 持久化的 id 在首次使用时用 REST 校验存活；不存在则重建
 *   - WS 在首帧前失败 → 认为内核已死，重建并重试一次
 */
export function createJupyterKernelRunner(deps: CodeRunnerDeps) {
  const baseUrl = deps.baseUrl ?? LOCAL_JUPYTER_BASE_URL
  const timeoutMs = deps.timeoutMs ?? DEFAULT_EXEC_TIMEOUT_MS
  const kernelName = deps.kernelName ?? DEFAULT_KERNEL_NAME
  const rest = createJupyterRest({ baseUrl, fetchImpl: deps.fetchImpl })
  const store: KernelStore = deps.kernelStore ?? createLocalStorageKernelStore()

  const injected = deps.transport
  const transportFactory: TransportFactory =
    typeof injected === 'function' ? injected : () => injected as ChannelTransport

  const session = createMsgId()
  /** 进程内缓存：命中它就不再发 REST。 */
  let kernelId: string | null = deps.managedKernelId ?? null
  /**
   * 内核正在等的输入请求（`input_request`）。
   *
   * `parentId` 必须是 **input_request 帧自己的 msg_id**；`resumeTimer` 由当次执行的闭包提供 ——
   * 用户输入期间不计入执行超时（旧站 StdinInput 也是独立超时）。
   */
  let pendingInput: { parentId: string; resumeTimer: () => void } | null = null
  /** 当前执行中的通道（replyStdin 用）。 */
  let active: ChannelTransport | null = null

  /**
   * 内核状态（**帧推导**，对齐 yalong 的 `kernelStatus`）。
   *
   * 取值来源只有两处，都不额外发探测请求：
   *   - iopub 的 `status.execution_state`（`busy` / `idle`）—— 协议层本来就在收；
   *   - REST 建内核 / 连接失败的**结果**（`starting` / `dead` / `no-kernel`）。
   */
  let kernelStatus: KernelStatus = deps.managedKernelId ? 'idle' : 'no-kernel'
  const statusListeners = new Set<(status: KernelStatus) => void>()

  function setStatus(next: KernelStatus): void {
    if (kernelStatus === next) return
    kernelStatus = next
    for (const listener of [...statusListeners]) {
      try {
        listener(next)
      } catch {
        /* 订阅者自己的异常不该影响执行链路 */
      }
    }
  }

  function dropKernel(): void {
    kernelId = null
    store.clear()
    setStatus('dead')
  }

  /** Jupyter 的 `execution_state` → 我们的内核状态（未知取值按 `idle`，能查到就说明活着）。 */
  function mapKernelState(state: string): KernelStatus {
    if (state === 'busy') return 'busy'
    if (state === 'starting') return 'starting'
    if (state === 'dead') return 'dead'
    return 'idle'
  }

  /**
   * B：**主动探一次**真实状态（`GET /api/kernels/<id>`，**不建内核**）。
   *
   * 解决两件事：
   *  1. 页面刚打开时状态是 `no-kernel`（只有跑过一次才知道真值）→ 刷新后明明内核活着却显示"未连接"；
   *  2. 空闲期内核被杀/被别处占用 → 只在"回到前台"那一刻纠正（由 `runner.ts` 挂 focus 监听）。
   *
   * 注意：这里**绝不新建内核** —— 探活是无副作用动作，建内核只发生在真正要执行时。
   */
  async function probeStatus(): Promise<void> {
    const id = kernelId ?? store.read()
    if (id === null) {
      setStatus('no-kernel')
      return
    }
    const state = await rest.kernelState(id)
    if (state === null) {
      // 持久化里的那个已经没了：丢掉 id（若就是当前内核）
      if (kernelId === id) dropKernel()
      else {
        // 还没采纳它（没跑过）→ 连持久化一起清掉，别留着每次再探一遍
        store.clear()
        setStatus('no-kernel')
      }
      return
    }
    if (kernelId === null) kernelId = id // 采纳持久化的内核（复用，不新建）
    setStatus(mapKernelState(state))
  }

  async function ensureKernel(signal?: AbortSignal): Promise<string> {
    if (kernelId !== null) return kernelId

    const persisted = store.read()
    if (persisted !== null && (await rest.kernelExists(persisted, signal))) {
      kernelId = persisted
      setStatus('idle')
      return persisted
    }
    signal?.throwIfAborted()
    if (persisted !== null) dropKernel()

    setStatus('starting')
    const created = await rest.createKernel(kernelName)
    kernelId = created
    store.write(created)
    setStatus('idle')
    return created
  }

  async function executeOn(
    id: string,
    code: string,
    opts: RunOptions | undefined,
    retried: boolean,
  ): Promise<RunResult> {
    const transport = transportFactory(channelsUrl(baseUrl, id))
    active = transport
    const acc = createAccumulator()
    const msgId = createMsgId()

    return await new Promise<RunResult>((resolve, reject) => {
      let settled = false
      let timer: ReturnType<typeof setTimeout> | null = null
      let offMessage: () => void = () => {}
      let offError: () => void = () => {}
      const abort = () => succeed({ ...toRunResult(acc), status: 'aborted' })

      const armTimer = (): void => {
        if (timer !== null) clearTimeout(timer)
        timer = setTimeout(() => {
          // 超时兜底：先在 REST 上打断，避免学生代码在机器上空转
          void rest.interruptKernel(id).catch(() => {})
          const partial = toRunResult(acc)
          succeed({
            ...partial,
            error: {
              ename: 'TimeoutError',
              evalue: `执行超过 ${Math.round(timeoutMs / 1000)} 秒仍未结束（已尝试中断内核）`,
            },
            status: 'error',
          })
        }, timeoutMs)
      }

      const cleanup = (): void => {
        if (timer !== null) clearTimeout(timer)
        pendingInput = null
        offMessage()
        offError()
        opts?.signal?.removeEventListener('abort', abort)
        transport.close()
        if (active === transport) active = null
      }

      const succeed = (result: RunResult): void => {
        if (settled) return
        settled = true
        cleanup()
        setStatus('idle')
        resolve(result)
      }

      const fail = (err: unknown): void => {
        if (settled) return
        settled = true
        cleanup()
        // 通道/发送层失败 = 这个内核不可用了（下一次执行会重建）
        setStatus('dead')
        reject(err instanceof Error ? err : new Error(String(err)))
      }

      /** 连接层失败：首帧都没收到 → 认为内核已死，重建后重试一次。 */
      const onTransportError = (err: unknown): void => {
        if (settled) return
        if (!deps.managedKernelId && deps.retryOnChannelFailure !== false && !acc.matched && !retried) {
          settled = true
          cleanup()
          dropKernel()
          void (async () => {
            try {
              const fresh = await ensureKernel()
              resolve(await executeOn(fresh, code, opts, true))
            } catch (e) {
              reject(e instanceof Error ? e : new Error(String(e)))
            }
          })()
          return
        }
        fail(
          err instanceof LocalExecutorError
            ? err
            : new LocalExecutorError('channel_error', `内核通道失败：${String(err)}`),
        )
      }

      offMessage = transport.onMessage((raw) => {
        const outBefore = acc.stdout.length
        const errBefore = acc.stderr.length
        const outcome = applyFrame(acc, raw, msgId)
        if (!outcome.matched) return

        // ★ A：内核自己说的执行状态（iopub `status`）优先于我们的推断 ——
        //   这样同一内核上由别处发起的执行也能被看见（不再只有"我们发请求时才算忙"）。
        if (outcome.executionState === 'busy') setStatus('busy')
        else if (outcome.executionState === 'idle') setStatus('idle')
        else if (outcome.executionState === 'starting') setStatus('starting')

        if (opts?.onStream) {
          if (acc.stdout.length > outBefore) opts.onStream(acc.stdout.slice(outBefore), 'stdout')
          if (acc.stderr.length > errBefore) opts.onStream(acc.stderr.slice(errBefore), 'stderr')
        }
        if (outcome.output !== undefined) opts?.onOutput?.(outcome.output)
        if (outcome.inputRequest !== undefined) {
          // 内核在等输入：暂停执行超时，等 `replyStdin` 回包后再续上
          if (timer !== null) {
            clearTimeout(timer)
            timer = null
          }
          pendingInput = { parentId: acc.inputRequest?.msgId ?? '', resumeTimer: armTimer }
          opts?.onInputRequest?.(outcome.inputRequest)
        }
        if (outcome.done) succeed(toRunResult(acc))
      })
      offError = transport.onError ? transport.onError(onTransportError) : () => {}

      if (opts?.signal?.aborted) {
        abort()
        return
      }
      opts?.signal?.addEventListener('abort', abort, { once: true })
      armTimer()

      // send 可能同步抛（传输已关闭等）：必须走 fail，否则定时器与订阅不会被清理
      try {
        // `allow_stdin: true`：学生代码里的 `input()` 会把请求发回来（旧站同样开着）
        transport.send(buildExecuteRequest({ msgId, session, code, allowStdin: true }))
        setStatus('busy')
      } catch (e) {
        fail(e)
      }
    })
  }

  return {
    async run(code: string, opts?: RunOptions): Promise<RunResult> {
      const id = await ensureKernel(opts?.signal)
      if (opts?.signal?.aborted) return { stdout: '', stderr: '', status: 'aborted' }
      try {
        return await executeOn(id, code, opts, false)
      } catch (error) {
        // Revalidate the persisted kernel on the next click without replaying this run.
        if (!deps.managedKernelId && deps.retryOnChannelFailure === false) kernelId = null
        throw error
      }
    },

    async interrupt(): Promise<void> {
      if (kernelId === null) return
      await rest.interruptKernel(kernelId)
    },

    async restart(): Promise<void> {
      const id = await ensureKernel()
      // ★ C：重启也要推进状态（原来成功/失败都不更新，于是"之前是 dead 就一直是 dead"）
      setStatus('starting')
      try {
        await rest.restartKernel(id)
        setStatus('idle')
      } catch (error) {
        if (deps.managedKernelId || deps.retryOnChannelFailure === false) throw error
        // 内核已消失（或 REST 不可用）时退化为"丢掉 id、下次执行重建"
        dropKernel()
      }
    },

    async replyStdin(text: string): Promise<void> {
      const transport = active
      if (!transport) return
      const pending = pendingInput
      // ★ `parent_header.msg_id` 必须是 **input_request 自己的 msg_id**（不是 execute_request 的）
      transport.send(
        buildInputReply({ msgId: createMsgId(), session, parentId: pending?.parentId ?? '', value: text }),
      )
      pendingInput = null
      // 用户输入期间不计入执行超时：回包后重新计时
      pending?.resumeTimer()
    },

    /** 内核状态（一次性读取）。 */
    status: (): KernelStatus => kernelStatus,

    /**
     * 订阅内核状态变化；**订阅时立即回调一次当前值**（对齐 yalong 的 subscribeStatus，
     * 让页面不必先拉一次再开始监听）。返回退订函数。
     */
    subscribeStatus: (listener: (status: KernelStatus) => void): (() => void) => {
      statusListeners.add(listener)
      listener(kernelStatus)
      return () => {
        statusListeners.delete(listener)
      }
    },

    /** 主动探一次真实状态（不建内核）；见 `probeStatus` 的说明。 */
    probeStatus,
  }
}

// ── 小工具 ─────────────────────────────────────────────────────

function trimSlash(url: string): string {
  return url.replace(/\/+$/, '')
}

function resolveFetch(impl?: FetchLike): FetchLike {
  if (impl) return impl
  const globalFetch = globalThis.fetch as FetchLike | undefined
  if (!globalFetch) {
    throw new LocalExecutorError('fetch_unavailable', '当前环境没有 fetch，无法连接本地 Jupyter')
  }
  return globalFetch
}

function asRecord(value: unknown): Record<string, unknown> | null {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) return null
  return value as Record<string, unknown>
}

function asNumber(value: unknown): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : 0
}
