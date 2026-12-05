import { createJupyterKernelRunner } from './jupyter/client'
import type { CodeRunnerDeps, RunOptions, RunResult } from './types'

/**
 * `CodeRunner` —— **纯端口**（ADR-0005 §4）。
 *
 * 业务组件只依赖本接口，永不 import `jupyter/`。
 * 于是"换掉 Jupyter"（例如改成 fusion 内核 / 容器池）只需要换一个工厂实现。
 *
 * ★ 与 `LocalAgent` 刻意分成两个端口：
 *   本端口是"跑学生代码"，学生写死循环时它会卡住甚至崩掉；
 *   本地文件操作（下载/检测/打开）不能被它连累，故另立端口（ADR-0006 §5 缺陷 2）。
 */
export interface CodeRunner {
  /**
   * 跑一段代码。
   *
   * `opts` 就是 `RunOptions`（`onStream` 流式 / `onInputRequest` 的 `input()` /
   * `onOutput` 富输出）。★ 这里以前只声明了 `onStream`，比实现窄 —— 于是"传
   * `onInputRequest` / `onOutput`"全靠对象展开绕过多余属性检查，事件适配层一用就报错。
   */
  run(code: string, opts?: RunOptions): Promise<RunResult>
  interrupt(): Promise<void>
  restart(): Promise<void>
  replyStdin(text: string): Promise<void>
}

/**
 * 端口 → 实现 的唯一装配点（依赖注入式构造）。
 *
 * `deps.transport` 接受 `ChannelTransport`（调用方已持有连接）或
 * `TransportFactory`（推荐：内核 id 是 REST 创建后才知道的，每个内核一条 channels 连接）。
 * `deps.fetchImpl` / `deps.kernelStore` / `deps.timeoutMs` 都可由单测注入替身 ——
 * 因此执行链路的单测完全离线，不连真实 Jupyter。
 */
export function createJupyterCodeRunner(deps: CodeRunnerDeps): CodeRunner {
  return createJupyterKernelRunner(deps)
}
