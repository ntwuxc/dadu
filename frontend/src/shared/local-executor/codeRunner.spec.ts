import { describe, expect, it, vi } from 'vitest'

import { createJupyterCodeRunner } from './codeRunner'
import { channelsUrl } from './jupyter/client'
import { createMemoryKernelStore, type KernelStore } from './kernelStore'
import {
  FakeTransport,
  createFetchStub,
  displayFrame,
  errorFrame,
  executeRequestOf,
  idleFrame,
  inputRequestFrame,
  replyFrame,
  resultFrame,
  streamFrame,
  tick,
  waitFor,
  type FetchStub,
} from './testing'
import type { TransportFactory } from './transport'
import type { RunOptions } from './types'

interface SetupOptions {
  stub?: FetchStub
  store?: KernelStore
  timeoutMs?: number
  managedKernelId?: string
  retryOnChannelFailure?: boolean
}

function setup(opts: SetupOptions = {}) {
  const stub = opts.stub ?? createFetchStub()
  const transports: FakeTransport[] = []
  const urls: string[] = []
  const factory: TransportFactory = (url) => {
    urls.push(url)
    const transport = new FakeTransport()
    transports.push(transport)
    return transport
  }
  const store = opts.store ?? createMemoryKernelStore()
  const runner = createJupyterCodeRunner({
    transport: factory,
    fetchImpl: stub.fetchImpl,
    kernelStore: store,
    timeoutMs: opts.timeoutMs ?? 5_000,
    managedKernelId: opts.managedKernelId,
    retryOnChannelFailure: opts.retryOnChannelFailure,
  })
  return { stub, transports, urls, store, runner }
}

/** 起一次 run，等到 execute_request 已经发出，返回那条假传输。 */
async function startRun(
  runner: ReturnType<typeof createJupyterCodeRunner>,
  transports: FakeTransport[],
  code: string,
  opts?: RunOptions,
) {
  const promise = runner.run(code, opts)
  const index = transports.length
  await waitFor(() => transports.length > index && (transports[index]?.sent.length ?? 0) === 1)
  const transport = transports[index]
  if (!transport) throw new Error('传输未建立')
  return { promise, transport, ...executeRequestOf(transport) }
}

describe('shared/local-executor codeRunner', () => {
  it('桌面内核发送代码后断开，首帧未到也不重试', async () => {
    const { runner, transports, urls } = setup({ managedKernelId: 'desktop-kernel' })
    const { promise, transport } = await startRun(runner, transports, 'print("只执行一次")')
    const failed = expect(promise).rejects.toThrow('内核通道失败')
    transport.fail(new Error('connection lost'))
    await failed
    expect(urls).toHaveLength(1)
    expect(urls[0]).toContain('/desktop-kernel/channels')
    expect(transport.sent).toHaveLength(1)
  })

  it('浏览器学生端断线后保留内核供下一次点击检查，当前代码不重发', async () => {
    const { runner, transports, urls, stub } = setup({ retryOnChannelFailure: false })
    const first = await startRun(runner, transports, 'print("first")')
    const failed = expect(first.promise).rejects.toThrow('内核通道失败')
    first.transport.fail(new Error('socket lost'))
    await failed
    expect(urls).toHaveLength(1)

    const second = await startRun(runner, transports, 'print("second")')
    second.transport.emit(idleFrame(second.msgId))
    await expect(second.promise).resolves.toMatchObject({ status: 'ok' })
    expect(urls[1]).toBe(urls[0])
    expect(stub.callsTo('/api/kernels/kernel-1', 'GET')).toHaveLength(1)
    expect(stub.createdKernels()).toBe(1)
  })

  it('把 stream + execute_result 组装成 stdout，且只在 idle 时 resolve', async () => {
    const { transports, runner } = setup()
    const chunks: string[] = []

    const { promise, transport, msgId, content } = await startRun(runner, transports, 'print("hi")\n1+1', {
      onStream: (chunk) => chunks.push(chunk),
    })

    expect(content['code']).toBe('print("hi")\n1+1')
    expect(content['silent']).toBe(false)
    // P5 起开着：学生代码里的 `input()` 会把请求发回来（旧站同样）
    expect(content['allow_stdin']).toBe(true)

    let settled = false
    void promise.then(() => {
      settled = true
    })

    // ── 容错：无关帧 / 垃圾帧一律忽略，且绝不抛异常 ──
    // （旧项目的真实缺陷：服务端下发合法 JSON null 时 onmessage 抛 TypeError → 丢帧）
    transport.emit(null)
    transport.emit(undefined)
    transport.emit(42)
    transport.emit('{"bad json"')
    transport.emit('null')
    transport.emit(streamFrame('someone-else', '不该出现\n'))
    transport.emit(replyFrame('someone-else', 'ok'))
    await tick()
    expect(settled).toBe(false)

    transport.emit(streamFrame(msgId, 'hi\n'))
    transport.emit(resultFrame(msgId, '2'))
    transport.emit(replyFrame(msgId, 'ok'))
    await tick()
    // ★ 关键：收到 execute_reply(ok) 还**不能** resolve，必须等 iopub 的 idle
    expect(settled).toBe(false)

    transport.emit(idleFrame(msgId))
    const result = await promise

    expect(result.stdout).toBe('hi\n2')
    expect(result.stderr).toBe('')
    expect(result.error).toBeUndefined()
    expect(result.status).toBe('ok')
    expect(chunks.join('')).toBe('hi\n2')
    expect(transport.closed).toBe(true)
  })

  it('stderr 单独归集，error 帧组装成 error（traceback 保留在 error 上）', async () => {
    const { transports, runner } = setup()
    const stderrChunks: string[] = []

    const { promise, transport, msgId } = await startRun(runner, transports, '1/0', {
      onStream: (chunk, stream) => {
        if (stream === 'stderr') stderrChunks.push(chunk)
      },
    })

    transport.emit(streamFrame(msgId, 'warn\n', 'stderr'))
    transport.emit(errorFrame(msgId, 'ZeroDivisionError', 'division by zero', ['Traceback…', 'ZeroDivisionError: division by zero']))
    transport.emit(replyFrame(msgId, 'error'))
    transport.emit(idleFrame(msgId))

    const result = await promise

    expect(result.stdout).toBe('')
    expect(result.stderr).toBe('warn\n')
    expect(result.error?.ename).toBe('ZeroDivisionError')
    expect(result.error?.evalue).toBe('division by zero')
    expect(result.error?.traceback).toContain('ZeroDivisionError')
    expect(result.status).toBe('error')
    expect(stderrChunks).toEqual(['warn\n'])
  })

  it('KeyboardInterrupt（或 execute_reply=aborted）判定为 aborted', async () => {
    const { transports, runner } = setup()
    const { promise, transport, msgId } = await startRun(runner, transports, 'while True: pass')

    transport.emit(errorFrame(msgId, 'KeyboardInterrupt', ''))
    transport.emit(replyFrame(msgId, 'aborted'))
    transport.emit(idleFrame(msgId))

    const result = await promise

    expect(result.status).toBe('aborted')
  })

  it('traceback 里的 ANSI 颜色码会被剥掉（真机返回的是带色文本）', async () => {
    const { transports, runner } = setup()
    const { promise, transport, msgId } = await startRun(runner, transports, '1/0')

    transport.emit(
      errorFrame(msgId, 'ZeroDivisionError', 'division by zero', [
        '\u001b[0;31m---\u001b[0m',
        '\u001b[0;31mZeroDivisionError\u001b[0m: division by zero',
      ]),
    )
    transport.emit(idleFrame(msgId))

    const result = await promise

    expect(result.error?.traceback).toContain('ZeroDivisionError: division by zero')
    expect(result.error?.traceback).not.toContain('\u001b')
  })

  it('★ interrupt 走 REST（POST /api/kernels/<id>/interrupt），不占用 WS，且能吃掉 204 空 body', async () => {
    const { stub, transports, runner } = setup()
    const { promise, transport, msgId } = await startRun(runner, transports, '1')

    transport.emit(idleFrame(msgId))
    await promise

    // 真机实测：interrupt 返回 204 No Content，response.json() 会抛 SyntaxError
    await expect(runner.interrupt()).resolves.toBeUndefined()

    expect(stub.callsTo('/api/kernels/kernel-1/interrupt', 'POST')).toHaveLength(1)
    // WS 上只发过一条 execute_request，没有任何"中断"消息
    expect(transport.sent).toHaveLength(1)
  })

  it('★ 内核复用：第二次 run 不再新建内核', async () => {
    const { stub, transports, runner } = setup()

    for (let i = 0; i < 2; i += 1) {
      const { promise, transport, msgId } = await startRun(runner, transports, `print(${i})`)
      transport.emit(streamFrame(msgId, `${i}\n`))
      transport.emit(idleFrame(msgId))
      const result = await promise
      expect(result.stdout).toBe(`${i}\n`)
    }

    expect(stub.callsTo('/api/kernels', 'POST')).toHaveLength(1)
    expect(stub.createdKernels()).toBe(1)
    expect(transports).toHaveLength(2)
  })

  it('localStorage 里的内核仍存活：直接复用，不新建', async () => {
    const store = createMemoryKernelStore()
    store.write('kernel-1')
    const stub = createFetchStub({ existingKernels: ['kernel-1'] })
    const { transports, runner } = setup({ stub, store })

    const { promise, transport, msgId } = await startRun(runner, transports, '1')
    transport.emit(idleFrame(msgId))
    await promise

    expect(stub.createdKernels()).toBe(0)
    expect(stub.callsTo('/api/kernels/kernel-1', 'GET')).toHaveLength(1)
  })

  it('持久化的内核已死：自动重建并覆盖存储里的 id', async () => {
    const store = createMemoryKernelStore()
    store.write('dead-kernel')
    const stub = createFetchStub()
    const { transports, runner } = setup({ stub, store })

    const { promise, transport, msgId } = await startRun(runner, transports, '1')
    transport.emit(idleFrame(msgId))
    await promise

    expect(stub.createdKernels()).toBe(1)
    expect(store.read()).toBe('kernel-1')
  })

  it('通道在首帧前失败：认为内核已死，重建并重试一次', async () => {
    const { stub, transports, runner } = setup()

    const { promise, transport } = await startRun(runner, transports, '1')
    transport.fail(new Error('ws error'))

    await waitFor(() => transports.length === 2 && (transports[1]?.sent.length ?? 0) === 1)
    const retried = transports[1]
    if (!retried) throw new Error('重试的传输未建立')
    expect(transport.closed).toBe(true)

    const { msgId } = executeRequestOf(retried)
    retried.emit(idleFrame(msgId))

    const result = await promise

    expect(result.status).toBe('ok')
    expect(stub.createdKernels()).toBe(2)
  })

  it('★ 超时兜底：不无限等 idle，并按 REST 打断内核', async () => {
    const { stub, transports, runner } = setup({ timeoutMs: 30 })

    const { promise, transport } = await startRun(runner, transports, 'while True: pass')
    expect(transport.sent).toHaveLength(1)

    const result = await promise

    expect(result.status).toBe('error')
    expect(result.error?.ename).toBe('TimeoutError')
    await waitFor(() => stub.callsTo('/api/kernels/kernel-1/interrupt', 'POST').length === 1)
    expect(transport.closed).toBe(true)
  })

  it('restart 走 REST restart；replyStdin 无执行时是空操作', async () => {
    const { stub, transports, runner } = setup()
    const { promise, transport, msgId } = await startRun(runner, transports, '1')
    transport.emit(idleFrame(msgId))
    await promise

    await runner.restart()
    expect(stub.callsTo('/api/kernels/kernel-1/restart', 'POST')).toHaveLength(1)

    await expect(runner.replyStdin('42')).resolves.toBeUndefined()
    expect(transport.sent).toHaveLength(1)
  })

  it('channels 地址由 http 派生为 ws，且带内核 id', () => {
    expect(channelsUrl('http://127.0.0.1:7655', 'abc')).toBe(
      'ws://127.0.0.1:7655/api/kernels/abc/channels',
    )
    expect(channelsUrl('https://127.0.0.1:7655/', 'a b')).toBe(
      'wss://127.0.0.1:7655/api/kernels/a%20b/channels',
    )
  })

  it('Jupyter 不可达时 run 抛出可读的 LocalExecutorError', async () => {
    const failing = createFetchStub({ fail: true })
    const transports: FakeTransport[] = []
    const runner = createJupyterCodeRunner({
      transport: () => {
        const t = new FakeTransport()
        transports.push(t)
        return t
      },
      fetchImpl: failing.fetchImpl,
      kernelStore: createMemoryKernelStore(),
      timeoutMs: 100,
    })

    await expect(runner.run('1')).rejects.toMatchObject({ code: 'local_jupyter_unreachable' })
    expect(transports).toHaveLength(0)
  })

  it('onStream 按增量回调流式分块', async () => {
    const { transports, runner } = setup()
    const spy = vi.fn()
    const { promise, transport, msgId } = await startRun(runner, transports, 'print(1)', {
      onStream: (chunk) => {
        spy(chunk)
      },
    })
    transport.emit(streamFrame(msgId, '1\n'))
    transport.emit(idleFrame(msgId))
    await promise
    expect(spy).toHaveBeenCalledWith('1\n')
  })

  it('★★ `input()` 交互：内核请求输入 → 回调 UI；回包 parent 用 input_request 的 msg_id', async () => {
    const { transports, runner } = setup()
    const requests: { prompt: string; password: boolean }[] = []

    const { promise, transport, msgId } = await startRun(runner, transports, 'name = input("姓名：")\n', {
      onInputRequest: (request) => requests.push(request),
    })

    // ★ 替身与**真机同通道**：`input_request` 由内核发在 **stdin 通道**上。
    //   （早期替身写成了 iopub，于是"真机上收不到输入请求"这个 bug 在单测里被掩盖了 ——
    //   现在协议层按 `msg_type` 判定，这条用例就是那个 bug 的回归守卫。）
    transport.emit(inputRequestFrame(msgId, '姓名：', { msgId: 'input-1' }))
    await waitFor(() => requests.length === 1)
    expect(requests[0]).toEqual({ prompt: '姓名：', password: false })
    // 等用户输入期间不发 idle，所以 run 还没结束
    expect(transport.sent).toHaveLength(1)

    await runner.replyStdin('张三')
    const reply = transport.sent[1] as { channel: string; header: { msg_type: string }; parent_header: { msg_id: string }; content: { value: string } }
    expect(reply.channel).toBe('stdin')
    expect(reply.header.msg_type).toBe('input_reply')
    // ★ 必须是 input_request 帧自己的 msg_id，不是 execute_request 的
    expect(reply.parent_header.msg_id).toBe('input-1')
    expect(reply.content.value).toBe('张三')

    transport.emit(streamFrame(msgId, '你好 张三\n'))
    transport.emit(idleFrame(msgId))
    const result = await promise
    expect(result.stdout).toBe('你好 张三\n')
  })

  it('★★ 富输出：非 text/plain 的 mime bundle 进 outputs 并回调；text/plain 仍进 stdout', async () => {
    const { transports, runner } = setup()
    const seen: Record<string, string>[] = []

    const { promise, transport, msgId } = await startRun(runner, transports, 'plot()', {
      onOutput: (output) => seen.push(output.data),
    })

    transport.emit(
      displayFrame(msgId, {
        'text/plain': '<Figure size 640x480>',
        'image/png': 'BASE64PNG',
        'text/html': '<b>hi</b>',
      }),
    )
    await waitFor(() => seen.length === 1)
    expect(seen[0]).toEqual({ 'image/png': 'BASE64PNG', 'text/html': '<b>hi</b>' })

    transport.emit(idleFrame(msgId))
    const result = await promise
    // 纯文本照旧进 stdout（既有行为不变），富内容单列
    expect(result.stdout).toContain('<Figure size 640x480>')
    expect(result.outputs).toEqual([{ data: { 'image/png': 'BASE64PNG', 'text/html': '<b>hi</b>' } }])
  })

})
