import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { webSocketTransportFactory } from './transport'

/**
 * 假 WebSocket：只实现 transport.ts 用到的那几个成员。
 * 有了它，`webSocketTransportFactory` 也能离线单测（真实实现只在学生机浏览器里跑）。
 */
class FakeWebSocket {
  static instances: FakeWebSocket[] = []

  readonly url: string
  readonly sent: string[] = []
  closed = false
  private listeners = new Map<string, ((ev: unknown) => void)[]>()

  constructor(url: string) {
    this.url = url
    FakeWebSocket.instances.push(this)
  }

  addEventListener(type: string, cb: (ev: unknown) => void): void {
    const list = this.listeners.get(type) ?? []
    list.push(cb)
    this.listeners.set(type, list)
  }

  removeEventListener(type: string, cb: (ev: unknown) => void): void {
    const list = this.listeners.get(type)
    if (!list) return
    this.listeners.set(
      type,
      list.filter((handler) => handler !== cb),
    )
  }

  send(data: string): void {
    this.sent.push(data)
  }

  close(): void {
    this.closed = true
  }

  emit(type: string, ev: unknown = {}): void {
    for (const handler of [...(this.listeners.get(type) ?? [])]) handler(ev)
  }
}

function lastSocket(): FakeWebSocket {
  const socket = FakeWebSocket.instances[FakeWebSocket.instances.length - 1]
  if (!socket) throw new Error('未创建 WebSocket')
  return socket
}

describe('shared/local-executor transport', () => {
  beforeEach(() => {
    FakeWebSocket.instances = []
    vi.stubGlobal('WebSocket', FakeWebSocket)
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('用传入的 URL 建连，未 open 前的 send 会排队、open 后按 JSON 发出', () => {
    const transport = webSocketTransportFactory('ws://127.0.0.1:7655/api/kernels/k1/channels')
    const socket = lastSocket()

    // 握手是异步的：此刻 send 不能抛 InvalidStateError，必须先排队
    transport.send({ header: { msg_type: 'execute_request' } })
    expect(socket.sent).toHaveLength(0)

    socket.emit('open')
    expect(socket.url).toBe('ws://127.0.0.1:7655/api/kernels/k1/channels')
    expect(socket.sent).toEqual(['{"header":{"msg_type":"execute_request"}}'])

    // open 之后直接发
    transport.send('already-a-string')
    expect(socket.sent).toHaveLength(2)
    expect(socket.sent[1]).toBe('already-a-string')
  })

  it('onMessage 把 event.data 交给回调；退订后不再收到', () => {
    const transport = webSocketTransportFactory('ws://x/1')
    const socket = lastSocket()
    const received: unknown[] = []
    const off = transport.onMessage((msg) => received.push(msg))

    socket.emit('message', { data: '{"a":1}' })
    expect(received).toEqual(['{"a":1}'])

    off()
    socket.emit('message', { data: '{"a":2}' })
    expect(received).toHaveLength(1)
  })

  it('onError 在 error 与 close 两种情况下都会通知（可退订）', () => {
    const transport = webSocketTransportFactory('ws://x/1')
    const socket = lastSocket()
    const errors: unknown[] = []
    const off = transport.onError?.((err) => errors.push(err)) ?? (() => {})

    socket.emit('error')
    expect(errors).toHaveLength(1)

    socket.emit('close')
    expect(errors).toHaveLength(2)

    off()
    socket.emit('close')
    expect(errors).toHaveLength(2)
  })

  it('close 关闭底层连接', () => {
    const transport = webSocketTransportFactory('ws://x/1')
    transport.close()
    expect(lastSocket().closed).toBe(true)
  })
})
