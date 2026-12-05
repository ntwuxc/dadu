import { describe, expect, it } from 'vitest'

import { PYTHON_KERNEL, findPythonKernel, probeCapabilities } from './capabilities'
import { LOCAL_JUPYTER_BASE_URL, LOCAL_JUPYTER_ORIGIN_LABEL } from './endpoint'
import { TEST_BASE_URL, createFetchStub, jsonResponse } from './testing'
import type { FetchLike } from './types'

describe('shared/local-executor capabilities', () => {
  it('浏览器按内核语言发现自定义名称的 Python 内核', async () => {
    const fetchImpl: FetchLike = async () => jsonResponse({
      default: 'julia',
      kernelspecs: {
        'python3': { spec: { language: 'julia' } },
        'classroom-env': { spec: { language: 'Python' } },
      },
    })

    await expect(findPythonKernel({ fetchImpl }, new AbortController().signal)).resolves.toBe('classroom-env')
  })

  it('可达：返回 kernels / defaultKernel / pythonAvailable', async () => {
    const stub = createFetchStub({ kernels: ['gonb', 'python3'] })

    const caps = await probeCapabilities({ fetchImpl: stub.fetchImpl })

    expect(caps.reachable).toBe(true)
    expect(caps.kernels).toEqual(['gonb', 'python3'])
    expect(caps.defaultKernel).toBe('python3')
    expect(caps.pythonAvailable).toBe(true)
    expect(caps.probeError).toBeUndefined()
  })

  it('可达但没有 python3 内核：pythonAvailable=false（"运行"据此禁用）', async () => {
    const stub = createFetchStub({ kernels: ['gonb'], defaultKernel: 'gonb' })

    const caps = await probeCapabilities({ fetchImpl: stub.fetchImpl })

    expect(caps.reachable).toBe(true)
    expect(caps.defaultKernel).toBe('gonb')
    expect(caps.pythonAvailable).toBe(false)
    expect(caps.kernels).not.toContain(PYTHON_KERNEL)
  })

  it('不可达：不抛异常，返回 reachable=false 与原因', async () => {
    const failing: FetchLike = () => Promise.reject(new TypeError('Failed to fetch'))

    const caps = await probeCapabilities({ fetchImpl: failing })

    expect(caps.reachable).toBe(false)
    expect(caps.kernels).toEqual([])
    expect(caps.defaultKernel).toBeNull()
    expect(caps.pythonAvailable).toBe(false)
    expect(caps.probeError).toContain('Failed to fetch')
  })

  it('/api/status 通但 /api/kernelspecs 失败：仍 reachable，但没有内核信息', async () => {
    const stub = createFetchStub({ kernelspecsFails: true })

    const caps = await probeCapabilities({ fetchImpl: stub.fetchImpl })

    expect(caps.reachable).toBe(true)
    expect(caps.kernels).toEqual([])
    expect(caps.defaultKernel).toBeNull()
    expect(caps.pythonAvailable).toBe(false)
    expect(caps.probeError).toBeTruthy()
  })

  it('★ 默认探测地址就是字面量 127.0.0.1:7655（换 LAN IP 会被混合内容拦死）', async () => {
    const urls: string[] = []
    const fetchImpl: FetchLike = (input) => {
      urls.push(input)
      return Promise.resolve(jsonResponse({ kernels: 0, connections: 0, kernelspecs: {} }))
    }

    await probeCapabilities({ fetchImpl })

    // 只允许 loopback 字面量：localhost / LAN IP 都会破坏 ADR-0006 §2 的混合内容豁免
    expect(LOCAL_JUPYTER_BASE_URL).toMatch(/^http:\/\/127\.0\.0\.1:7655$/)
    expect(LOCAL_JUPYTER_ORIGIN_LABEL).toBe('127.0.0.1:7655')
    expect(urls[0]).toBe(`${TEST_BASE_URL}/api/status`)
    expect(urls[1]).toBe(`${TEST_BASE_URL}/api/kernelspecs`)
  })
})
