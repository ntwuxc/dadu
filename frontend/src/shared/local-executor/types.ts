/**
 * 本地执行器的**叶子类型**（只做 `import type`，无运行时依赖，避免环形依赖）。
 * 移植自 tianji shared/local-executor/types.ts；RichOutput 在 dadu 本地定义。
 */
import type { KernelStore } from './kernelStore'
import type { ChannelTransport, TransportFactory } from './transport'

/** 富输出（mime bundle，不含 text/plain —— 纯文本已累进 stdout）。 */
export interface RichOutput {
  data: Record<string, string>
}

/** 一次执行的最终状态。 */
export type RunStatus = 'ok' | 'error' | 'aborted'

/**
 * **内核**状态（与"一次执行的结果" RunStatus 是两件事）。
 * 取值来源是帧推导（iopub 的 status.execution_state）+ REST 建/丢内核的结果。
 */
export type KernelStatus = 'no-kernel' | 'starting' | 'busy' | 'idle' | 'dead'

/** 内核回传的错误（Jupyter `error` 帧）。 */
export interface RunError {
  ename: string
  evalue: string
  /** traceback 多行文本（已 join；内核未给则为 undefined） */
  traceback?: string
}

/** 执行选项。 */
export interface RunOptions {
  /** Cancel connection setup before any code is sent. */
  signal?: AbortSignal
  /** 流式回调：stream 帧逐块送达时调用；最终 RunResult 仍是完整输出。 */
  onStream?: (chunk: string, stream: 'stdout' | 'stderr') => void
  /**
   * 内核请求输入（input_request）：UI 弹输入框，用户回填后调 replyStdin。
   * 等待用户输入期间不计入执行超时。
   */
  onInputRequest?: (request: { prompt: string; password: boolean }) => void
  /** 富输出到达（display_data / execute_result 里非 text/plain 的部分）。 */
  onOutput?: (output: RichOutput) => void
}

/** 一次执行的结果。 */
export interface RunResult {
  stdout: string
  stderr: string
  error?: RunError
  status: RunStatus
  /** 富输出按到达顺序；手工构造的测试替身可以不带，消费侧按 `?? []` 处理。 */
  outputs?: RichOutput[]
}

/** 依赖注入式构造参数：单测注入假 transport + 假 fetch，完全不碰真实网络。 */
export interface CodeRunnerDeps {
  /** 推荐 TransportFactory（内核 id 要等 REST 创建后才知道）；也接受单条 ChannelTransport。 */
  transport: ChannelTransport | TransportFactory
  /** 默认取 endpoint.ts 的 LOCAL_JUPYTER_BASE_URL。 */
  baseUrl?: string
  fetchImpl?: FetchLike
  /** 内核 id 持久化（默认 localStorage，key = dadu-jupyter-kernel）。 */
  kernelStore?: KernelStore
  /** 单次执行超时兜底（毫秒）：内置默认 10 分钟，VITE_JUPYTER_EXEC_TIMEOUT_MS 可覆盖。 */
  timeoutMs?: number
  /** 新建内核时用的 kernelspec 名，默认 python3。 */
  kernelName?: string
  /** Student executors control fallback themselves to avoid replay after a send. */
  retryOnChannelFailure?: boolean
  /** An already verified kernel owned by the desktop client. */
  managedKernelId?: string
}

/** 最小 fetch 契约 —— 便于单测注入替身。 */
export type FetchLike = (
  input: string,
  init?: {
    method?: string
    body?: string
    headers?: Record<string, string>
    signal?: AbortSignal
  },
) => Promise<ResponseLike>

export interface ResponseLike {
  ok: boolean
  status: number
  json: () => Promise<unknown>
  text?: () => Promise<string>
}

/** 本地执行器唯一的错误类型：调用方只需 catch 它，不接触 fetch/WebSocket。 */
export class LocalExecutorError extends Error {
  readonly code: string

  constructor(code: string, message: string) {
    super(message)
    this.name = 'LocalExecutorError'
    this.code = code
  }
}