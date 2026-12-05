import { afterEach, describe, expect, it, vi } from 'vitest'

import type { CodeRunner } from './codeRunner'
import { createJupyterKernelRunner } from './jupyter/client'
import { createMemoryKernelStore } from './kernelStore'
import {
  currentRunner,
  existingRunner,
  installRunner,
  runnerStatus,
  subscribeRunnerStatus,
  type RunnerWithStatus,
} from './runner'
import {
  FakeTransport,
  createFetchStub,
  executeRequestOf,
  frame,
  idleFrame,
  waitFor,
} from './testing'
import type { TransportFactory } from './transport'
import type { KernelStatus } from './types'

/** 不带状态的替身（`CodeRunner` 端口的最小实现）。 */
function plainRunner(): CodeRunner {
  return {
    run: async () => ({ stdout: '', stderr: '', status: 'ok', outputs: [] }),
    interrupt: async () => undefined,
    restart: async () => undefined,
    replyStdin: async () => undefined,
  }
}

afterEach(() => {
  // 每个用例都从"真实实现"重新开始：本文件改的是模块级单例
  installRunner(null)
})

describe('shared/local-executor runner 单例', () => {
  it('★ installRunner 换掉当前 runner；传 null 恢复真实实现', () => {
    const fake = plainRunner()
    installRunner(fake)
    // 替身不带状态方法 → 退化为 no-kernel（不抛）
    expect(runnerStatus()).toBe('no-kernel')

    installRunner(null)
    expect(currentRunner()).not.toBe(fake)
    expect(runnerStatus()).toBe('no-kernel')
  })

  it('★ 替身不带状态：订阅只给一次快照，退订是空操作', () => {
    installRunner(plainRunner())
    const seen: KernelStatus[] = []
    const off = subscribeRunnerStatus((s) => seen.push(s))
    expect(seen).toEqual(['no-kernel'])
    expect(() => off()).not.toThrow()
  })

  it('★ 带状态的实现：订阅立即回调当前值，之后跟随变化，退订后不再回调', () => {
    installRunner(currentRunner()) // 真实 runner（此时状态是 no-kernel）
    const seen: KernelStatus[] = []
    const off = subscribeRunnerStatus((s) => seen.push(s))
    expect(seen).toEqual(['no-kernel'])
    expect(runnerStatus()).toBe('no-kernel')
    off()
  })

  /**
   * ★★ 真实 bug 的回归（2026-10-02 教学页实测："代码在跑、状态写未连接"）。
   *
   * 课堂页的代码块在**挂载时**就订阅状态，而第一次执行才建 runner。修复前：
   * `current === null` → 只回调一次 `'no-kernel'` → 之后新建的 runner 跟这个订阅者无关，
   * 状态永远停在"未连接"（`watchForeground` 的前台探活也在被跳过的分支里）。
   */
  it('★★ 订阅早于第一次执行：订阅时就把 runner 建出来（否则状态永远停在"未连接"）', () => {
    installRunner(null)
    expect(existingRunner()).toBeNull() // 页面刚打开：还没人跑过代码

    const seen: KernelStatus[] = []
    const off = subscribeRunnerStatus((s) => seen.push(s))

    // ★ 关键：订阅之后单例已经存在 —— 第一次 `currentRunner().run(...)` 用的就是它，
    //   它随后的 starting / busy / idle 才推得到这里。
    expect(existingRunner()).not.toBeNull()
    expect(seen).toEqual(['no-kernel'])
    off()
  })

  it('★ 状态变化经模块订阅送达；退订后不再送', () => {
    const listeners = new Set<(status: KernelStatus) => void>()
    const fake: RunnerWithStatus = {
      ...plainRunner(),
      status: () => 'no-kernel' as KernelStatus,
      subscribeStatus: (listener: (status: KernelStatus) => void) => {
        listeners.add(listener)
        return () => listeners.delete(listener)
      },
    }
    installRunner(fake)

    const seen: KernelStatus[] = []
    const off = subscribeRunnerStatus((s) => seen.push(s))
    const push = (status: KernelStatus): void => {
      for (const listener of listeners) listener(status)
    }
    push('starting')
    push('busy')
    push('idle')
    expect(seen).toEqual(['starting', 'busy', 'idle'])

    off()
    push('busy')
    expect(seen).toEqual(['starting', 'busy', 'idle'])
  })

  it('★★ 状态由**帧推导**：no-kernel → starting → idle → busy → idle（不额外发探测请求）', async () => {
    const stub = createFetchStub()
    const transports: FakeTransport[] = []
    const factory: TransportFactory = () => {
      const transport = new FakeTransport()
      transports.push(transport)
      return transport
    }
    const runner = createJupyterKernelRunner({
      transport: factory,
      fetchImpl: stub.fetchImpl,
      kernelStore: createMemoryKernelStore(),
      timeoutMs: 5_000,
    })

    const seen: KernelStatus[] = []
    const off = runner.subscribeStatus((s) => seen.push(s))
    expect(seen).toEqual(['no-kernel']) // 订阅即快照

    const running = runner.run('print(1)')
    await waitFor(() => (transports[0]?.sent.length ?? 0) === 1)
    const { msgId } = executeRequestOf(transports[0]!)
    transports[0]!.emit(idleFrame(msgId))
    await running

    expect(seen).toEqual(['no-kernel', 'starting', 'idle', 'busy', 'idle'])

    off()
    expect(seen).toHaveLength(5)
  })

  it('★★ A：内核自己发的 status 帧也更新状态（别处发起的执行也看得见）', async () => {
    const stub = createFetchStub()
    const transports: FakeTransport[] = []
    const factory: TransportFactory = () => {
      const transport = new FakeTransport()
      transports.push(transport)
      return transport
    }
    const runner = createJupyterKernelRunner({
      transport: factory,
      fetchImpl: stub.fetchImpl,
      kernelStore: createMemoryKernelStore(),
      timeoutMs: 5_000,
    })
    const seen: KernelStatus[] = []
    const off = runner.subscribeStatus((s) => seen.push(s))

    const running = runner.run('print(1)')
    await waitFor(() => (transports[0]?.sent.length ?? 0) === 1)
    const { msgId } = executeRequestOf(transports[0]!)
    // 内核自己报 busy（真机会在收到 execute_request 后立刻发这一帧）
    transports[0]!.emit(
      frame({
        channel: 'iopub',
        msgType: 'status',
        parentId: msgId,
        content: { execution_state: 'busy' },
      }),
    )
    expect(seen).toContain('busy')
    transports[0]!.emit(idleFrame(msgId))
    await running
    off()
  })

  it('★★ C：重启内核会推进状态（starting → idle；失败则 dead）', async () => {
    const stub = createFetchStub()
    const runner = createJupyterKernelRunner({
      transport: () => new FakeTransport(),
      fetchImpl: stub.fetchImpl,
      kernelStore: createMemoryKernelStore(),
      timeoutMs: 5_000,
    })
    const seen: KernelStatus[] = []
    const off = runner.subscribeStatus((s) => seen.push(s))

    await runner.restart()
    expect(seen).toContain('starting')
    expect(seen[seen.length - 1]).toBe('idle')
    off()
  })

  it('★★ B：probeStatus 用 GET /api/kernels/<id> 探活，不新建内核；也能纠正持久化的内核', async () => {
    const stub = createFetchStub({ existingKernels: ['kernel-9'], kernelStates: { 'kernel-9': 'busy' } })
    const store = createMemoryKernelStore()
    store.write('kernel-9') // 模拟"刷新页面后 localStorage 里还有内核 id"
    const runner = createJupyterKernelRunner({
      transport: () => new FakeTransport(),
      fetchImpl: stub.fetchImpl,
      kernelStore: store,
      timeoutMs: 5_000,
    })

    await runner.probeStatus?.()

    expect(runner.status()).toBe('busy')
    expect(stub.createdKernels()).toBe(0) // 探活绝不建内核
  })

  it('★★ B：探活发现持久化的内核已死 → 丢掉并报 dead', async () => {
    const stub = createFetchStub()
    const store = createMemoryKernelStore()
    store.write('kernel-gone')
    const runner = createJupyterKernelRunner({
      transport: () => new FakeTransport(),
      fetchImpl: stub.fetchImpl,
      kernelStore: store,
      timeoutMs: 5_000,
    })

    await runner.probeStatus?.()

    expect(runner.status()).toBe('no-kernel')
    expect(store.read()).toBeNull()
  })

  it('★★ B：订阅时探一次 + 回到前台（focus）再探；退订后不再探', async () => {
    const probeStatus = vi.fn(async () => undefined)
    const fake: RunnerWithStatus = {
      ...plainRunner(),
      status: () => 'idle' as KernelStatus,
      subscribeStatus: (listener: (status: KernelStatus) => void) => {
        listener('idle')
        return () => undefined
      },
      probeStatus,
    }
    installRunner(fake)

    const off = subscribeRunnerStatus(() => undefined)
    await Promise.resolve()
    expect(probeStatus).toHaveBeenCalledTimes(1) // 订阅即探一次

    window.dispatchEvent(new Event('focus'))
    await Promise.resolve()
    expect(probeStatus).toHaveBeenCalledTimes(2) // 回到前台再探

    off()
    window.dispatchEvent(new Event('focus'))
    await Promise.resolve()
    expect(probeStatus).toHaveBeenCalledTimes(2) // 没人听了就不探了
  })
})
