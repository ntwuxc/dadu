/**
 * 学生机能力上报：探测本机 Jupyter 后把结果报给 dadu 后端（教师合规视图用）。
 * 上报是纯信息性的：失败绝不影响课堂页面，也不影响本地运行。
 */
import { sendJSON } from './api'
import { probeCapabilities } from './local-executor/capabilities'

export async function probeAndReport(): Promise<void> {
  const caps = await probeCapabilities()
  try {
    await sendJSON('/api/capabilities', 'POST', {
      reachable: caps.reachable,
      pythonAvailable: caps.pythonAvailable,
      kernels: caps.kernels,
      probeError: caps.probeError ?? '',
    })
  } catch {
    // 服务端不可达时静默：学生页照常上课
  }
}