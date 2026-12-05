import { afterEach, describe, expect, it, vi } from 'vitest'

import { probeAndReport } from './capabilityReport'

interface Call {
  url: string
  method: string
  body?: string
}

function stubFetch(opts: { jupyterDown?: boolean; reportFails?: boolean } = {}) {
  const calls: Call[] = []
  vi.stubGlobal('fetch', (url: string, init?: { method?: string; body?: string }) => {
    const method = init?.method ?? 'GET'
    calls.push({ url, method, body: init?.body })
    if (url.startsWith('http://127.0.0.1:7655')) {
      if (opts.jupyterDown) return Promise.reject(new TypeError('Failed to fetch'))
      if (url.endsWith('/api/status')) {
        return Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve({ kernels: 0 }) })
      }
      return Promise.resolve({
        ok: true,
        status: 200,
        json: () => Promise.resolve({ default: 'python3', kernelspecs: { python3: {} } }),
      })
    }
    if (url === '/api/capabilities') {
      if (opts.reportFails) return Promise.resolve({ ok: false, status: 500, json: () => Promise.resolve({ error: 'boom' }) })
      return Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve({ ok: true }) })
    }
    return Promise.reject(new Error(`unexpected url ${url}`))
  })
  return calls
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('shared/capabilityReport', () => {
  it('探测可达：把白名单字段 POST 到 /api/capabilities', async () => {
    const calls = stubFetch()
    await probeAndReport()
    const report = calls.find((c) => c.url === '/api/capabilities')
    expect(report?.method).toBe('POST')
    expect(JSON.parse(report?.body ?? '{}')).toEqual({
      reachable: true,
      pythonAvailable: true,
      kernels: ['python3'],
      probeError: '',
    })
  })

  it('Jupyter 未起：仍上报 reachable=false（教师端要看见这台机器不合规）', async () => {
    const calls = stubFetch({ jupyterDown: true })
    await probeAndReport()
    const report = calls.find((c) => c.url === '/api/capabilities')
    const body = JSON.parse(report?.body ?? '{}') as { reachable: boolean; probeError: string }
    expect(body.reachable).toBe(false)
    expect(body.probeError).toContain('Failed to fetch')
  })

  it('上报失败不抛异常（课堂页面不受影响）', async () => {
    stubFetch({ reportFails: true })
    await expect(probeAndReport()).resolves.toBeUndefined()
  })
})