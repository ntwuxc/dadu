const sessionKey = 'dadu.desktop.session'

function sessionToken(): string {
  if (location.pathname !== '/student' || location.hostname !== '127.0.0.1') return ''
  const candidate = location.hash.slice(1)
  if (/^[0-9a-f]{64}$/.test(candidate)) {
    try {
      sessionStorage.setItem(sessionKey, candidate)
      history.replaceState(null, '', location.pathname + location.search)
    } catch {
      // The fragment still works when sessionStorage is disabled.
    }
    return candidate
  }
  try {
    return sessionStorage.getItem(sessionKey) ?? ''
  } catch {
    return ''
  }
}

const token = sessionToken()
export const isDesktopStudent = token !== ''
export const desktopSocketProtocol = `dadu.${token}`

export function desktopFetch(url: string, init: RequestInit = {}) {
  const headers = new Headers(init.headers)
  headers.set('X-Dadu-Session', token)
  return fetch(url, { ...init, headers, cache: 'no-store' })
}

export function desktopSocketURL(path: string) {
  return `ws://${location.host}${path}`
}
