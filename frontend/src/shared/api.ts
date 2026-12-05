import type { CodeChange } from './codeChanges'
import type { CodePresence } from './codePresence'
import type { PagePointer } from './pagePointer'

export async function getJSON<T>(url: string, signal?: AbortSignal): Promise<T> {
  const res = await fetch(url, { cache: 'no-store', signal })
  if (!res.ok) {
    throw new Error(`GET ${url} failed: ${res.status}`)
  }
  return res.json() as Promise<T>
}

export async function sendJSON<T>(url: string, method: string, body?: unknown): Promise<T> {
  const res = await fetch(url, {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  const data = (await res.json()) as T & { error?: string }
  if (!res.ok) {
    throw new Error(data.error ?? `${method} ${url} failed: ${res.status}`)
  }
  return data
}

export async function postBinary<T>(url: string, data: ArrayBuffer): Promise<T> {
  const res = await fetch(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/octet-stream' },
    body: data,
  })
  const json = (await res.json()) as T & { error?: string }
  if (!res.ok) {
    throw new Error(json.error ?? `POST ${url} failed: ${res.status}`)
  }
  return json
}

export interface WSMessage {
  type: 'hello' | 'publish' | 'section' | 'code' | 'code-presence' | 'page-pointer' | 'pong'
  classroomId?: string
  sequence?: number
  revision?: number
  hasPublished?: boolean
  sectionIndex?: number
  sectionId?: string
  index?: number
  blockId?: string
  code?: string
  changes?: CodeChange[]
  version?: number
  presence?: CodePresence | null
  pointer?: PagePointer | null
}

export function connectWS(
  onMessage: (msg: WSMessage) => void,
  onDisconnect: () => void,
) {
  const proto = location.protocol === 'https:' ? 'wss' : 'ws'
  let socket: WebSocket
  let reconnect: number | undefined
  let stopped = false

  function connect() {
    socket = new WebSocket(`${proto}://${location.host}/ws`)
    socket.onmessage = (event) => {
      if (stopped) return
      let message: WSMessage
      try {
        message = JSON.parse(event.data) as WSMessage
      } catch {
        return
      }
      onMessage(message)
    }
    socket.onclose = () => {
      if (stopped) return
      onDisconnect()
      reconnect = window.setTimeout(connect, 2000)
    }
  }

  connect()
  return {
    acknowledge(classroomId: string, revision: number) {
      if (socket.readyState === WebSocket.OPEN) {
        socket.send(JSON.stringify({ type: 'received', classroomId, revision }))
      }
    },
    close() {
      stopped = true
      if (reconnect !== undefined) window.clearTimeout(reconnect)
      socket.close()
    },
  }
}
