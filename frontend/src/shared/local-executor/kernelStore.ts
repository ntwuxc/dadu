/**
 * 内核 id 的持久化（tianji ADR-0006 §6）——「同一页面复用一个内核」的落地手段。
 * 刷新页面若每次都 POST /api/kernels，机房一天会累积成百上千个内核；
 * 持久化 id + 每次运行前校验存活，才能既"变量不丢"又"不无限累积"。
 */

export const KERNEL_STORAGE_KEY = 'dadu-jupyter-kernel'

export interface KernelStore {
  read: () => string | null
  write: (id: string) => void
  clear: () => void
}

/** 内存实现：无 localStorage 环境（SSR / 隐私模式）与单测用。 */
export function createMemoryKernelStore(): KernelStore {
  let value: string | null = null
  return {
    read: () => value,
    write: (id) => {
      value = id
    },
    clear: () => {
      value = null
    },
  }
}

/** localStorage 实现：任何读写失败退化为内存实现，绝不让"运行代码"因存储失败而失败。 */
export function createLocalStorageKernelStore(key: string = KERNEL_STORAGE_KEY): KernelStore {
  const memory = createMemoryKernelStore()
  const storage = safeStorage()
  if (!storage) return memory

  return {
    read: () => {
      try {
        return storage.getItem(key)
      } catch {
        return memory.read()
      }
    },
    write: (id) => {
      memory.write(id)
      try {
        storage.setItem(key, id)
      } catch {
        /* 持久化失败不影响本次会话 */
      }
    },
    clear: () => {
      memory.clear()
      try {
        storage.removeItem(key)
      } catch {
        /* 同上 */
      }
    },
  }
}

function safeStorage(): Storage | null {
  try {
    if (typeof localStorage === 'undefined') return null
    return localStorage
  } catch {
    return null
  }
}