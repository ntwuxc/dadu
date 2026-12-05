/**
 * Jupyter messaging（channels）协议的**纯逻辑**部分：造帧、读帧、累积结果。
 *
 * 这里没有任何 I/O —— 不碰 fetch、不碰 WebSocket。
 * 因此它是"协议与传输解耦"的核心：所有容错逻辑都可以用普通对象直接单测。
 *
 * 帧形状（实测）：
 * ```json
 * {
 *   "header":        { "msg_id": "...", "msg_type": "stream", "version": "5.3" },
 *   "parent_header": { "msg_id": "<本次 execute_request 的 msg_id>" },
 *   "metadata": {}, "content": { ... }, "channel": "iopub" | "shell" | "stdin"
 * }
 * ```
 */
import type { RichOutput, RunError, RunResult, RunStatus } from '../types'

export const PROTOCOL_VERSION = '5.3'

export function createMsgId(): string {
  const c: Crypto | undefined = globalThis.crypto
  if (c && typeof c.randomUUID === 'function') return c.randomUUID()
  return `msg-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`
}

export interface ExecuteRequestInput {
  msgId: string
  session: string
  code: string
  username?: string
  /** P3 固定 false：交互式输入（input()）留给 P4 的终端视图 */
  allowStdin?: boolean
}

/** 造一条 `execute_request`（channel = shell）。 */
export function buildExecuteRequest(input: ExecuteRequestInput): Record<string, unknown> {
  return {
    header: {
      msg_id: input.msgId,
      username: input.username ?? 'dadu',
      session: input.session,
      msg_type: 'execute_request',
      version: PROTOCOL_VERSION,
    },
    parent_header: {},
    metadata: {},
    content: {
      code: input.code,
      silent: false,
      store_history: true,
      user_expressions: {},
      allow_stdin: input.allowStdin ?? false,
      stop_on_error: true,
    },
    channel: 'shell',
  }
}

/** 造一条 `input_reply`（channel = stdin）—— `replyStdin` 用。 */
export function buildInputReply(input: {
  msgId: string
  session: string
  parentId: string
  value: string
}): Record<string, unknown> {
  return {
    header: {
      msg_id: input.msgId,
      username: 'dadu',
      session: input.session,
      msg_type: 'input_reply',
      version: PROTOCOL_VERSION,
    },
    parent_header: { msg_id: input.parentId },
    metadata: {},
    content: { value: input.value },
    channel: 'stdin',
  }
}

// ── 收窄工具（no-explicit-any：一律 unknown + 收窄）────────────────

function asRecord(value: unknown): Record<string, unknown> | null {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) return null
  return value as Record<string, unknown>
}

function asString(value: unknown): string {
  return typeof value === 'string' ? value : ''
}

function asStringArray(value: unknown): string[] {
  if (!Array.isArray(value)) return []
  const out: string[] = []
  for (const item of value as unknown[]) {
    if (typeof item === 'string') out.push(item)
  }
  return out
}

/** `content.data['text/plain']` 可能是 string，也可能是 string[]（分块）。 */
function textPlain(data: unknown): string {
  const record = asRecord(data)
  if (!record) return ''
  const value = record['text/plain']
  return typeof value === 'string' ? value : asStringArray(value).join('')
}

/** 任意 mime 载荷 → 字符串：string 原样、string[] 拼接、其余 JSON 序列化（`application/json`）。 */
function mimeText(value: unknown): string {
  if (typeof value === 'string') return value
  if (Array.isArray(value)) return asStringArray(value).join('')
  if (value === null || value === undefined) return ''
  try {
    return JSON.stringify(value)
  } catch {
    return ''
  }
}

/** 去掉 SGR（颜色）控制码 —— 内核 traceback 里带 `\u001b[0;31m` 之类。 */
function stripAnsi(text: string): string {
  // eslint-disable-next-line no-control-regex
  return text.replace(/\u001b\[[0-9;]*m/g, '')
}

/**
 * 把原始入参解析成帧。
 *
 * ★ 必须容忍垃圾输入：旧项目的真实缺陷是服务端下发合法 JSON `null` 时
 *   `onmessage` 里 `JSON.parse(...).header` 抛 TypeError，导致整条 WS 丢帧。
 *   这里 null / 数组 / 数字 / 坏 JSON 一律返回 null，由调用方当作"无关帧"跳过。
 */
export function parseFrame(raw: unknown): Record<string, unknown> | null {
  if (typeof raw === 'string') {
    try {
      return asRecord(JSON.parse(raw))
    } catch {
      return null
    }
  }
  return asRecord(raw)
}

export interface FrameView {
  channel: string
  msgType: string
  /** 本帧的 `header.msg_id`（回 `input_reply` 时要用它当 parent）。 */
  msgId: string
  parentId: string
  content: Record<string, unknown>
}

export function viewFrame(raw: unknown): FrameView | null {
  const frame = parseFrame(raw)
  if (!frame) return null
  const header = asRecord(frame['header'])
  const parent = asRecord(frame['parent_header'])
  return {
    channel: asString(frame['channel']),
    msgType: header ? asString(header['msg_type']) : '',
    msgId: header ? asString(header['msg_id']) : '',
    parentId: parent ? asString(parent['msg_id']) : '',
    content: asRecord(frame['content']) ?? {},
  }
}

// ── 执行结果累积 ────────────────────────────────────────────────

export interface ExecutionAccumulator {
  stdout: string
  stderr: string
  error: RunError | null
  /** execute_reply 的 status（ok / error / aborted） */
  replyStatus: string
  /** 收到过属于本次请求的帧 */
  matched: boolean
  /** 收到 status: idle（= 本次执行结束，唯一的正常终止条件） */
  idle: boolean
  /** 富输出（非 text/plain 的 mime bundle），按到达顺序。 */
  outputs: RichOutput[]
  /**
   * 最近一次 `input_request`（内核在等用户输入）。
   *
   * `msgId` 是 **input_request 帧自身的 msg_id** —— 回 `input_reply` 时
   * `parent_header.msg_id` 必须是它（不是 execute_request 的）。
   */
  inputRequest: { msgId: string; prompt: string; password: boolean } | null
}

export function createAccumulator(): ExecutionAccumulator {
  return {
    stdout: '',
    stderr: '',
    error: null,
    replyStatus: '',
    matched: false,
    idle: false,
    outputs: [],
    inputRequest: null,
  }
}

export interface FrameOutcome {
  /** 这一帧是否属于本次执行 */
  matched: boolean
  /** 本次执行是否已结束（idle） */
  done: boolean
  /** 这一帧是内核的输入请求（UI 要弹输入框）。 */
  inputRequest?: { prompt: string; password: boolean }
  /** 这一帧带来了富输出（UI 可以增量渲染）。 */
  output?: RichOutput
  /**
   * iopub `status` 帧带来的**内核执行状态**（`busy` / `idle` / `starting`）。
   *
   * ★ 与 `done` 的分工：`done` 只说"本次执行结束了"；`executionState` 是**内核自己说的**
   *   "我现在忙/闲"。调用方据此更新内核状态 —— 这样"同一内核上由别处发起的执行"
   *   （另一个标签页、终端、浮动编辑器）也能被看见，而不是靠我们发请求时猜。
   */
  executionState?: string
}

/**
 * 吸收一帧。返回 `done: true` 当且仅当 iopub 的 `status.execution_state === 'idle'`。
 * 注意：`execute_reply` 只是权威 status 来源，**不能**用它提前结束 ——
 * iopub 的 execute_result / stream 帧可能晚于它到达。
 */
export function applyFrame(
  acc: ExecutionAccumulator,
  raw: unknown,
  msgId: string,
): FrameOutcome {
  const frame = viewFrame(raw)
  // 连上既有内核时可能收到历史帧；只认本次 msg_id
  if (!frame || frame.parentId !== msgId) return { matched: false, done: false }

  acc.matched = true

  let output: RichOutput | undefined
  let inputRequest: { prompt: string; password: boolean } | undefined
  let executionState: string | undefined
  if (frame.msgType === 'input_request') {
    // ★ 内核在 **`stdin` 通道**上发 `input_request`（不是 iopub）——这是 Jupyter messaging
    //   的通道分工：stdin 通道上「内核→客户端」是 input_request、「客户端→内核」是 input_reply。
    //   早期实现只在 `channel === 'iopub'` 里找它，于是真机上永远收不到输入请求
    //   （而单测替身把 channel 写成了 iopub，所以一直没暴露）。
    //   这里按 **msg_type** 判定，通道写错/服务端实现不同也都能收到。
    acc.inputRequest = {
      msgId: frame.msgId,
      prompt: asString(frame.content['prompt']),
      password: frame.content['password'] === true,
    }
    inputRequest = { prompt: acc.inputRequest.prompt, password: acc.inputRequest.password }
  } else if (frame.channel === 'iopub') {
    const before = acc.outputs.length
    applyIopub(acc, frame)
    if (acc.outputs.length > before) output = acc.outputs[acc.outputs.length - 1]
    if (frame.msgType === 'status') {
      const state = asString(frame.content['execution_state'])
      if (state !== '') executionState = state
    }
  } else if (frame.channel === 'shell' && frame.msgType === 'execute_reply') {
    acc.replyStatus = asString(frame.content['status'])
  }

  return {
    matched: true,
    done: acc.idle,
    ...(output ? { output } : {}),
    ...(inputRequest ? { inputRequest } : {}),
    ...(executionState === undefined ? {} : { executionState }),
  }
}

/**
 * 把 `data`（mime bundle）里**非 `text/plain`** 的部分收成富输出。
 *
 * 为什么排除 `text/plain`：纯文本已经累进 `stdout`（既有行为与断言都依赖它），
 * 富内容单独成块由 UI 渲染 —— 两边都收会让同一段输出显示两遍。
 */
function richOutputOf(data: unknown): RichOutput | null {
  const record = asRecord(data)
  if (record === null) return null
  const bundle: Record<string, string> = {}
  for (const [mime, value] of Object.entries(record)) {
    if (mime === 'text/plain') continue
    const text = mimeText(value)
    if (text !== '') bundle[mime] = text
  }
  if (Object.keys(bundle).length === 0) return null
  return { data: bundle }
}

function applyIopub(acc: ExecutionAccumulator, frame: FrameView): void {
  switch (frame.msgType) {
    case 'stream': {
      const text = asString(frame.content['text'])
      if (asString(frame.content['name']) === 'stderr') {
        acc.stderr += text
      } else {
        acc.stdout += text
      }
      break
    }
    case 'execute_result':
    case 'display_data': {
      // 纯文本照旧累进 stdout（既有行为），富内容（图片 / HTML / JSON）另收一块
      acc.stdout += textPlain(frame.content['data'])
      const rich = richOutputOf(frame.content['data'])
      if (rich !== null) acc.outputs.push(rich)
      break
    }
    // ★ `input_request` 不在这里处理：内核把它发在 **stdin 通道**上，
    //   见 `applyFrame` 里按 msg_type 判定的那一支（这里只看 iopub 帧）。
    case 'error': {
      const traceback = asStringArray(frame.content['traceback'])
      const error: RunError = {
        ename: asString(frame.content['ename']) || 'Error',
        evalue: asString(frame.content['evalue']),
      }
      // 内核的 traceback 带 ANSI 颜色码（真机实测），UI 是 <pre> 不会解释它们，
      // 留着只会变成乱码，所以在协议层就剥掉。
      if (traceback.length > 0) error.traceback = stripAnsi(traceback.join('\n'))
      acc.error = error
      break
    }
    case 'status':
      if (asString(frame.content['execution_state']) === 'idle') acc.idle = true
      break
    default:
      break
  }
}

export function finalStatus(acc: ExecutionAccumulator): RunStatus {
  if (acc.replyStatus === 'aborted') return 'aborted'
  if (acc.error) return acc.error.ename === 'KeyboardInterrupt' ? 'aborted' : 'error'
  if (acc.replyStatus === 'error') return 'error'
  return 'ok'
}

export function toRunResult(acc: ExecutionAccumulator): RunResult {
  const result: RunResult = {
    stdout: acc.stdout,
    stderr: acc.stderr,
    status: finalStatus(acc),
    outputs: [...acc.outputs],
  }
  if (acc.error) result.error = acc.error
  return result
}
