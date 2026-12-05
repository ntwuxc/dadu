/**
 * 本地执行器单测的**离线替身**（不属于运行时代码，只被 *.spec.ts import）。
 *
 * 提供三件东西：
 *   - `createFetchStub`：假 REST（status / kernelspecs / kernels / interrupt / restart）
 *   - `FakeTransport`：假 channels 传输，可手动喂帧、手动触发连接失败
 *   - 帧构造函数：把 Jupyter 的 iopub / shell 帧写成普通对象
 *
 * 因此所有协议相关用例都不连任何真实网络 / socket（ADR-0006 的硬要求）。
 */
import { LOCAL_JUPYTER_BASE_URL } from './endpoint'
import type { ChannelTransport } from './transport'
import type { FetchLike, ResponseLike } from './types'

/**
 * 单测用的基址 —— **直接取生产常量**，绝不在测试里另写一份字面量，
 * 否则"地址唯一来源"就被测试破坏了（capabilities.spec.ts 另有正则守卫它必须是 loopback）。
 */
export const TEST_BASE_URL = LOCAL_JUPYTER_BASE_URL

export function jsonResponse(body: unknown, status = 200): ResponseLike {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: () => Promise.resolve(body),
  }
}

/**
 * 忠实模拟 Jupyter 的 204 No Content（真机实测：`POST /interrupt` 就是 204，
 * 此时 `response.json()` 会抛 SyntaxError）。
 * 假替身必须复刻这个行为，否则离线测试会漏掉真机上必现的 bug。
 */
export function emptyResponse(status = 204): ResponseLike {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: () => Promise.reject(new SyntaxError('Unexpected end of JSON input')),
  }
}

// ── 假 REST ────────────────────────────────────────────────────

export interface FetchCall {
  url: string
  method: string
  body: string | undefined
}

export interface FetchStubOptions {
  /** 已存在的内核 id：`GET /api/kernels/<id>` 返回 200，其余 404 */
  existingKernels?: string[]
  /** 每个已存在内核的 `execution_state`（探活用；缺省 `idle`） */
  kernelStates?: Record<string, string>
  /** `/api/kernelspecs` 返回的 kernelspec 名 */
  kernels?: string[]
  defaultKernel?: string
  /** 所有请求直接失败（模拟"没起 Jupyter"） */
  fail?: boolean
  /** `/api/status` 通，但 `/api/kernelspecs` 500 */
  kernelspecsFails?: boolean
  baseUrl?: string
}

export interface FetchStub {
  fetchImpl: FetchLike
  calls: FetchCall[]
  callsTo: (path: string, method?: string) => FetchCall[]
  createdKernels: () => number
}

export function createFetchStub(opts: FetchStubOptions = {}): FetchStub {
  const baseUrl = opts.baseUrl ?? TEST_BASE_URL
  const kernels = new Set(opts.existingKernels ?? [])
  const calls: FetchCall[] = []
  let created = 0

  const fetchImpl: FetchLike = async (input, init) => {
    const method = init?.method ?? 'GET'
    calls.push({ url: input, method, body: init?.body })
    if (opts.fail === true) throw new TypeError('Failed to fetch')

    const path = input.startsWith(baseUrl) ? input.slice(baseUrl.length) : input

    if (method === 'POST' && path === '/api/kernels') {
      created += 1
      const id = `kernel-${created}`
      kernels.add(id)
      return jsonResponse({ id, name: 'python3' }, 201)
    }

    if (path === '/api/status') {
      return jsonResponse({ kernels: kernels.size, connections: 1 })
    }

    if (path === '/api/kernelspecs') {
      if (opts.kernelspecsFails === true) return jsonResponse({ message: 'boom' }, 500)
      const specs: Record<string, unknown> = {}
      for (const name of opts.kernels ?? ['gonb', 'python3']) specs[name] = { name }
      return jsonResponse({ default: opts.defaultKernel ?? 'python3', kernelspecs: specs })
    }

    const single = /^\/api\/kernels\/([^/]+)$/.exec(path)
    if (single) {
      const id = single[1] ?? ''
      return kernels.has(id)
        ? jsonResponse({ id, name: 'python3', execution_state: opts.kernelStates?.[id] ?? 'idle' })
        : jsonResponse({ message: 'not found' }, 404)
    }

    if (/^\/api\/kernels\/[^/]+\/interrupt$/.test(path)) return emptyResponse(204)
    if (/^\/api\/kernels\/[^/]+\/restart$/.test(path)) {
      const id = /^\/api\/kernels\/([^/]+)\/restart$/.exec(path)?.[1] ?? 'kernel-1'
      return jsonResponse({ id, name: 'python3' })
    }

    return jsonResponse({ message: 'not found' }, 404)
  }

  return {
    fetchImpl,
    calls,
    callsTo: (path, method) =>
      calls.filter((c) => c.url === `${baseUrl}${path}` && (method === undefined || c.method === method)),
    createdKernels: () => created,
  }
}

// ── 假传输 ─────────────────────────────────────────────────────

export class FakeTransport implements ChannelTransport {
  readonly sent: unknown[] = []
  closed = false
  private messageHandlers: ((msg: unknown) => void)[] = []
  private errorHandlers: ((err: unknown) => void)[] = []

  send(msg: unknown): void {
    this.sent.push(msg)
  }

  onMessage(cb: (msg: unknown) => void): () => void {
    this.messageHandlers.push(cb)
    return () => {
      this.messageHandlers = this.messageHandlers.filter((h) => h !== cb)
    }
  }

  onError(cb: (err: unknown) => void): () => void {
    this.errorHandlers.push(cb)
    return () => {
      this.errorHandlers = this.errorHandlers.filter((h) => h !== cb)
    }
  }

  close(): void {
    this.closed = true
  }

  /** 手动喂一帧（可以是任何垃圾输入，用来验证容错） */
  emit(raw: unknown): void {
    for (const handler of [...this.messageHandlers]) handler(raw)
  }

  /** 手动触发连接失败 */
  fail(err: unknown): void {
    for (const handler of [...this.errorHandlers]) handler(err)
  }
}

/** 取出 FakeTransport 上第一条 `execute_request` 的关键字段。 */
export function executeRequestOf(transport: FakeTransport): {
  msgId: string
  content: Record<string, unknown>
} {
  const raw = transport.sent[0] as
    | { header?: { msg_id?: string }; content?: Record<string, unknown> }
    | undefined
  return {
    msgId: raw?.header?.msg_id ?? '',
    content: raw?.content ?? {},
  }
}

// ── 帧构造 ─────────────────────────────────────────────────────

export interface FrameInput {
  channel: string
  msgType: string
  parentId: string
  content?: Record<string, unknown>
  /** 本帧的 `msg_id`（不传则随机）—— `input_request` 的用例要钉住它来断言回包 parent。 */
  msgId?: string
}

export function frame(input: FrameInput): Record<string, unknown> {
  return {
    header: {
      msg_id: input.msgId ?? `h-${input.msgType}-${Math.random().toString(36).slice(2, 8)}`,
      username: 'test',
      session: 'test-session',
      msg_type: input.msgType,
      version: '5.3',
    },
    parent_header: { msg_id: input.parentId },
    metadata: {},
    content: input.content ?? {},
    channel: input.channel,
  }
}

export function streamFrame(parentId: string, text: string, name: 'stdout' | 'stderr' = 'stdout') {
  return frame({ channel: 'iopub', msgType: 'stream', parentId, content: { name, text } })
}

export function resultFrame(parentId: string, text: string) {
  return frame({
    channel: 'iopub',
    msgType: 'execute_result',
    parentId,
    content: { data: { 'text/plain': text }, execution_count: 1 },
  })
}

export function errorFrame(parentId: string, ename: string, evalue: string, traceback: string[] = []) {
  return frame({
    channel: 'iopub',
    msgType: 'error',
    parentId,
    content: { ename, evalue, traceback },
  })
}

/** 内核请求输入（`input()`）：UI 要弹输入框，`replyStdin` 的 parent 是**本帧的 msg_id**。 */
export function inputRequestFrame(
  parentId: string,
  prompt: string,
  options: { password?: boolean; msgId?: string } = {},
) {
  return frame({
    // ★ `input_request` 走的是 **stdin 通道**（内核 → 客户端），不是 iopub。
    //   这里必须与真机一致：早期写成 iopub，于是"真机收不到输入请求"这个 bug
    //   在单测里被掩盖了很久。
    channel: 'stdin',
    msgType: 'input_request',
    parentId,
    ...(options.msgId === undefined ? {} : { msgId: options.msgId }),
    content: { prompt, password: options.password ?? false },
  })
}

/** 富输出（图片 / HTML / JSON）：mime bundle 里**不含** `text/plain` 的那部分才是"富"的。 */
export function displayFrame(parentId: string, data: Record<string, unknown>) {
  return frame({ channel: 'iopub', msgType: 'display_data', parentId, content: { data, metadata: {} } })
}

export function idleFrame(parentId: string) {
  return frame({
    channel: 'iopub',
    msgType: 'status',
    parentId,
    content: { execution_state: 'idle' },
  })
}

export function replyFrame(parentId: string, status: 'ok' | 'error' | 'aborted') {
  return frame({ channel: 'shell', msgType: 'execute_reply', parentId, content: { status } })
}

// ── 时间工具 ───────────────────────────────────────────────────

export function tick(ms = 0): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms))
}

/** 轮询等待条件成立（单测里避免"猜时序"）。 */
export async function waitFor(
  cond: () => boolean,
  label = '条件',
  timeoutMs = 2_000,
): Promise<void> {
  const started = Date.now()
  while (!cond()) {
    if (Date.now() - started > timeoutMs) throw new Error(`等待超时：${label}`)
    await tick(1)
  }
}
