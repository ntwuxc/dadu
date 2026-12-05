/**
 * 通道传输抽象 —— 把"怎么把消息送出去"与"Jupyter 协议说什么"彻底分开。
 * 替换 TransportFactory 即可在 vitest 里"手动喂帧"，不连任何 socket。
 */

/** 一条内核通道连接（ws://127.0.0.1:7655/api/kernels/<id>/channels）。 */
export interface ChannelTransport {
  send(msg: unknown): void
  /** 入参保持 unknown：解析与容错是协议层的责任。 */
  onMessage(cb: (msg: unknown) => void): () => void
  close(): void
  /** 连接失败/被关闭的通知；未提供时靠执行超时兜底。 */
  onError?(cb: (err: unknown) => void): () => void
}

/** 由 URL 造出一条传输 —— 内核 id 是运行时才知道的，所以注入的必须是工厂。 */
export type TransportFactory = (url: string) => ChannelTransport

/**
 * 全局 WebSocket 实现。两个细节：
 *   1. 发送排队：握手是异步的，new WebSocket() 后立刻 send 会抛 InvalidStateError。
 *   2. onError 同时挂 error 与 close：连接失败时浏览器只保证触发其中一个。
 */
export function createWebSocketTransport(url: string, options?: {
  protocol?: string
  openTimeoutMs: number
  onDispatch: () => void
}): ChannelTransport {
  const ws = new WebSocket(url, options?.protocol)
  const errors = new Set<(err: Error) => void>()
  const fail = (message: string) => {
    for (const listener of errors) listener(new Error(message))
  }
  const timer = options === undefined ? undefined : setTimeout(() => {
    fail('连接 Jupyter 通道超时')
    ws.close()
  }, options.openTimeoutMs)
  const onConnectionError = () => fail('Jupyter WebSocket 连接中断')
  ws.addEventListener('error', onConnectionError)
  ws.addEventListener('close', onConnectionError)
  const dispatch = (text: string) => {
    // Once a send is attempted, delivery is uncertain even if the socket fails.
    options?.onDispatch()
    ws.send(text)
  }
  const queue: string[] = []
  let opened = false

  ws.addEventListener('open', () => {
    clearTimeout(timer)
    opened = true
    try {
      for (const message of queue.splice(0)) dispatch(message)
    } catch {
      fail('无法向 Jupyter 发送代码')
      ws.close()
    }
  })

  return {
    send(msg) {
      const text = typeof msg === 'string' ? msg : JSON.stringify(msg)
      if (opened) {
        dispatch(text)
      } else {
        queue.push(text)
      }
    },

    onMessage(cb) {
      const handler = (ev: MessageEvent): void => {
        cb(ev.data)
      }
      ws.addEventListener('message', handler)
      return () => ws.removeEventListener('message', handler)
    },

    onError(cb) {
      errors.add(cb)
      return () => errors.delete(cb)
    },

    close() {
      clearTimeout(timer)
      errors.clear()
      ws.removeEventListener('error', onConnectionError)
      ws.removeEventListener('close', onConnectionError)
      ws.close()
    },
  }
}

export const webSocketTransportFactory: TransportFactory = createWebSocketTransport
