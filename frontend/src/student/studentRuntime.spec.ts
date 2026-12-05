import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

describe('网页学生端执行环境启动', () => {
  beforeEach(() => {
    history.replaceState(null, '', '/student')
    vi.resetModules()
  })
  afterEach(() => {
    history.replaceState(null, '', '/')
    vi.unstubAllGlobals()
  })

  it.each([
    { specs: { classroom: { spec: { language: 'python' } } }, engine: 'jupyter' },
    { specs: { julia: { spec: { language: 'julia' } } }, engine: 'brython' },
  ])('根据 Python 内核探测结果显示 $engine 就绪', async ({ specs, engine }) => {
    const baseUrl = 'http://127.0.0.1:7655'
    const fetch = vi.fn()
      .mockResolvedValueOnce({ ok: true, json: async () => ({ jupyterServer: baseUrl }) })
      .mockResolvedValueOnce({ ok: true, json: async () => ({ kernelspecs: specs }) })
    vi.stubGlobal('fetch', fetch)
    const { monitorExecutionStartup, executionState } = await import('../shared/executionRuntime')

    expect(executionState.engine).toBeNull()
    await monitorExecutionStartup(new AbortController().signal)

    expect(executionState).toMatchObject({ engine, status: '就绪', kernelReady: false })
    expect(fetch.mock.calls.map(([url]) => url)).toEqual(['/api/student-config', `${baseUrl}/api/kernelspecs`])
  })

  it('Jupyter 连接失败时显示 Brython 就绪', async () => {
    vi.stubGlobal('fetch', vi.fn()
      .mockResolvedValueOnce({ ok: true, json: async () => ({ jupyterServer: 'http://127.0.0.1:7655' }) })
      .mockRejectedValueOnce(new TypeError('Failed to fetch')))
    const { monitorExecutionStartup, executionState } = await import('../shared/executionRuntime')

    await monitorExecutionStartup(new AbortController().signal)

    expect(executionState).toMatchObject({ engine: 'brython', status: '就绪' })
  })

  it('未配置 Jupyter 时直接显示 Brython 就绪', async () => {
    const fetch = vi.fn().mockResolvedValue({ ok: true, json: async () => ({}) })
    vi.stubGlobal('fetch', fetch)
    const { monitorExecutionStartup, executionState } = await import('../shared/executionRuntime')

    await monitorExecutionStartup(new AbortController().signal)

    expect(executionState).toMatchObject({ engine: 'brython', status: '就绪' })
    expect(fetch).toHaveBeenCalledTimes(1)
  })
})
