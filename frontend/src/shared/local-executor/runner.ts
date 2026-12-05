/**
 * **进程级 runner 单例** —— 全项目唯一的"当前执行器"入口（对齐 yalong `shared/jupyter`）。
 *
 * # 为什么要有它
 *
 * 之前每个消费方各自 `createJupyterCodeRunner(...)`（`modules/{programming,live,flowchart}`
 * 三个 `localRun.ts` + `shared/floatWindow`），于是同一个页面里可能并存多个 runner 实例：
 * 它们靠 localStorage 里的同一个内核 id "撞"回同一个内核，但 `active` transport 与
 * `pendingInput` 是**每个实例各自的闭包** → A 处跑到 `input()` 时，B 处的 `replyStdin` 接不上。
 *
 * 收成一个单例之后：内核、stdin、中断、重启、状态都只有一份。
 *
 * # 与 yalong 的区别（有意保留 tianji 的两条缝）
 *
 *   - `installRunner(next)`：单测注入替身用（yalong 的 runtime 是无注入点的模块全局）；
 *     传 `null` = 恢复真实实现。
 *   - 真实实现仍走 `jupyter/`（REST + 手写 channels 协议），不引 `@jupyterlab/services`；
 *     内核 id 的持久化与存活校验（`kernelStore`）也留在实现里。
 *
 * ★ 本文件不认识 Vue、不认识组件；它只负责"当前用哪个 runner、它的状态怎么订阅"。
 */
import { createJupyterKernelRunner } from './jupyter/client'
import { webSocketTransportFactory } from './transport'
import type { CodeRunner } from './codeRunner'
import type { KernelStatus } from './types'

/** 带内核状态的 runner（`jupyter/` 的实现满足；测试替身可以不满足）。 */
export interface RunnerWithStatus extends CodeRunner {
  /** 一次性读取当前内核状态。 */
  status: () => KernelStatus
  /** 订阅内核状态变化；订阅时**立即回调一次当前值**。返回退订函数。 */
  subscribeStatus: (listener: (status: KernelStatus) => void) => () => void
  /** 主动探一次真实状态（不建内核）；替身可以不给。 */
  probeStatus?: () => Promise<void>
}

let current: CodeRunner | null = null

function createRunner(): RunnerWithStatus {
  // 建实例本身不发请求（内核是首次执行时才建的），因此这里可以放心懒初始化
  return createJupyterKernelRunner({ transport: webSocketTransportFactory })
}

/** 当前 runner（没有就建一个真实的）。 */
export function currentRunner(): CodeRunner {
  current ??= createRunner()
  return current
}

/**
 * 当前 runner，**没建过就返回 `null`**（不创建）。
 *
 * 给"没人跑过就别动作"的调用方用：中断 / 重启如果无条件建实例，`restart()` 会顺手
 * 建出一个内核（`restart` 内部要 `ensureKernel()`），而旧行为是"没跑过就什么也不做"。
 */
export function existingRunner(): CodeRunner | null {
  return current
}

/**
 * 换掉当前 runner（单测注入替身用）；传 `null` 恢复真实实现。
 *
 * ★ 替身可以是**普通 `CodeRunner`**（不带状态）：此时 `runnerStatus()` 退化为 `no-kernel`，
 *   `subscribeRunnerStatus()` 只回调一次快照、退订是空操作 —— 单测不必为了状态而多实现两个方法。
 */
export function installRunner(next: CodeRunner | null): void {
  current = next
}

function isStatusAware(runner: CodeRunner | null): runner is RunnerWithStatus {
  if (runner === null) return false
  const candidate = runner as Partial<RunnerWithStatus>
  return typeof candidate.status === 'function' && typeof candidate.subscribeStatus === 'function'
}

/** 当前内核状态（没有 runner / 替身不带状态时给 `no-kernel`）。 */
export function runnerStatus(): KernelStatus {
  return isStatusAware(current) ? current.status() : 'no-kernel'
}

/**
 * B：主动探一次真实状态（不建内核）。
 *
 * ★ 探活是"无副作用"动作：**绝不新建内核**，只在真正要执行时才建。
 *   替身没有这个能力时静默跳过（测试替身不必为此多实现一个方法）。
 */
export async function probeRunnerStatus(): Promise<void> {
  if (!isStatusAware(current)) return
  await current.probeStatus?.()
}

/** 有多少人在听状态（>0 才挂"回到前台探一次"）。 */
let statusSubscribers = 0
let foregroundBound = false

function onForeground(): void {
  // 用户切回页面/标签页的那一刻最相关：内核可能已经被杀，或正在被另一个标签页占用
  void probeRunnerStatus()
}

function watchForeground(): void {
  if (foregroundBound) return
  if (typeof window === 'undefined') return
  foregroundBound = true
  window.addEventListener('focus', onForeground)
  window.addEventListener('visibilitychange', onForeground)
  // 订阅的那一刻也先探一次（刷新后"未连接"就是这么纠正过来的）
  void probeRunnerStatus()
}

function unwatchForeground(): void {
  if (!foregroundBound) return
  if (typeof window === 'undefined') return
  foregroundBound = false
  window.removeEventListener('focus', onForeground)
  window.removeEventListener('visibilitychange', onForeground)
}

/**
 * 订阅当前 runner 的内核状态。
 *
 * ★ 状态源随 runner 走，所以这里**不缓存订阅**：换过 runner（`installRunner`）之后
 *   重新订阅会拿到新那一个的状态（页面重建时才发生，代价可忽略）。
 *
 * ★★ **订阅常常先于"第一次执行"**（页面刚打开、还没人跑过代码）：所以这里必须**先把
 *   runner 建出来再订阅**，不能"没有实例就只回一次快照" ——
 *   实测 bug（2026-10-02）：修复前这一支只回调一次 `'no-kernel'` 就结束，而第一次执行
 *   走的 `currentRunner()` 才新建的 runner 跟这个订阅者毫无关系 —— 于是**代码正在跑、
 *   输出在滚，控制行却一直写「内核：未连接」**，回到前台也不会纠正（那条探活挂在
 *   `watchForeground`，同样在被跳过的分支里）。只有"这个标签页里已经跑过一次"的页面
 *   才正常 —— 这正是"有时不正确"的来源。
 *
 *   建实例本身不发任何请求（内核是首次执行时才建的，见 `createRunner`），所以订阅时
 *   直接建出来没有代价。替身（`installRunner` 注入的不带状态实现）仍走"一次快照"的降级。
 */
export function subscribeRunnerStatus(listener: (status: KernelStatus) => void): () => void {
  const runner = currentRunner()
  if (!isStatusAware(runner)) {
    // 替身/不带状态：给一次快照就够（订阅者据此渲染"未连接"，不会白屏）
    listener('no-kernel')
    return () => {
      /* 没有真实订阅可退 */
    }
  }
  const off = runner.subscribeStatus(listener)
  statusSubscribers += 1
  watchForeground()
  return () => {
    off()
    statusSubscribers = Math.max(0, statusSubscribers - 1)
    if (statusSubscribers === 0) unwatchForeground()
  }
}

/**
 * 页面加载完成后预热内核（可选）：提前建内核、握手 WebSocket，
 * 让用户首次点「运行」时无感知延迟。
 *
 * 策略：在 `window.load` 后的空闲期调用 `warmupKernel()`。
 * 不想预热的页面（如文档阅读页）直接不调用即可。
 */
export async function warmupKernel(): Promise<void> {
  // 跑一段空代码触发 ensureKernel()；内部会复用已有内核或按需创建
  await currentRunner().run('')
}

/**
 * 内核状态的**中文文案**（显示在输出面板的控制行上）。
 *
 * ★ 收在这里而不是各页面各写一份：教学内容代码块、py 插槽、编程页都要显示同一句话，
 *   分散写就会出现"一处叫『就绪』、一处叫『空闲』"的漂移。
 */
export function kernelStatusText(status: KernelStatus): string {
  switch (status) {
    case 'busy':
      return '内核：运行中…'
    case 'starting':
      return '内核：启动中…'
    case 'idle':
      return '内核：就绪'
    case 'dead':
      return '内核：已断开'
    default:
      return '内核：未连接'
  }
}
