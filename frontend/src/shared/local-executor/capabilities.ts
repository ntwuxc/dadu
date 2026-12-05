/**
 * 能力探测 —— **唯一事实源**（ADR-0006 §3）。
 *
 * 硬规则：**特性开关只依赖探测结果，永不依赖「开发 / 生产」分支。**
 *
 * 两条不可违反的性质：
 *   1. **探测失败绝不抛异常**，只返回 `reachable: false`。
 *      页面据此优雅降级（"请启动本地 Jupyter" + 重试按钮），
 *      而不是弹一个 WebSocket 错误给正在上课的学生看。
 *   2. `fetch` 可注入，单测因此无需真实网络。
 */
import { LOCAL_JUPYTER_BASE_URL } from './endpoint'
import { createJupyterRest } from './jupyter/client'
import type { FetchLike } from './types'

/** 判定 `pythonAvailable` 用的 kernelspec 名。 */
export const PYTHON_KERNEL = 'python3'

/** 探测超时：本机地址，超过 3 秒基本就是"没起 Jupyter"。 */
export const DEFAULT_PROBE_TIMEOUT_MS = 3_000

export interface Capabilities {
  /** 127.0.0.1:7655 是否可达 */
  reachable: boolean
  /** 已安装内核清单（kernelspec 名） */
  kernels: string[]
  /** Jupyter 的默认内核 */
  defaultKernel: string | null
  /** kernels 里是否有 python3（P3 只跑 Python） */
  pythonAvailable: boolean
  /** 探测失败原因（仅用于排障与提示，UI 不按文案分支） */
  probeError?: string
  // P4 待补（ADR-0006 §3）：hasTkinter / hasDisplay / packages / serverVersion。
  // P3 不伪造这些字段 —— 拿不到的就不出现。
}

export interface ProbeOptions {
  baseUrl?: string
  fetchImpl?: FetchLike
  timeoutMs?: number
}

/**
 * 探测本机 Jupyter 能力。**永不 reject**。
 *
 * @example 页面降级
 * ```ts
 * const caps = await probeCapabilities()
 * if (!caps.reachable) showHint('请先启动本地 Jupyter（127.0.0.1:7655）')
 * ```
 */
export async function probeCapabilities(opts: ProbeOptions = {}): Promise<Capabilities> {
  const rest = createJupyterRest({
    baseUrl: opts.baseUrl ?? LOCAL_JUPYTER_BASE_URL,
    fetchImpl: opts.fetchImpl,
    timeoutMs: opts.timeoutMs ?? DEFAULT_PROBE_TIMEOUT_MS,
  })

  try {
    await rest.status()
  } catch (e) {
    return {
      reachable: false,
      kernels: [],
      defaultKernel: null,
      pythonAvailable: false,
      probeError: describe(e),
    }
  }

  try {
    const { kernels, defaultKernel } = await rest.kernelspecs()
    return {
      reachable: true,
      kernels,
      defaultKernel,
      pythonAvailable: kernels.includes(PYTHON_KERNEL),
    }
  } catch (e) {
    // /api/status 通了但 /api/kernelspecs 失败：服务器在，但没有内核信息。
    // 仍然 reachable（"运行"按钮是否禁用交给 pythonAvailable 决定）。
    return {
      reachable: true,
      kernels: [],
      defaultKernel: null,
      pythonAvailable: false,
      probeError: describe(e),
    }
  }
}

/** One request checks the kernel needed by the browser student runner. */
export async function findPythonKernel(opts: ProbeOptions, signal: AbortSignal): Promise<string | null> {
  const rest = createJupyterRest({ ...opts, timeoutMs: opts.timeoutMs ?? DEFAULT_PROBE_TIMEOUT_MS })
  const { pythonKernel } = await rest.kernelspecs(signal)
  return pythonKernel
}

function describe(e: unknown): string {
  return e instanceof Error ? e.message : String(e)
}
