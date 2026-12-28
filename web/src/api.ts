const USER_KEY = 'kb.devUser'
const TOKEN_KEY = 'kb.apiToken'

export function getDevUser(): string {
  try {
    return localStorage.getItem(USER_KEY) ?? ''
  } catch {
    return ''
  }
}

export function setDevUser(user: string): void {
  try {
    if (user) localStorage.setItem(USER_KEY, user)
    else localStorage.removeItem(USER_KEY)
  } catch {
    // localStorage can be unavailable in hardened browser contexts
  }
}

export function getApiToken(): string {
  try {
    return localStorage.getItem(TOKEN_KEY) ?? ''
  } catch {
    return ''
  }
}

export function setApiToken(token: string): void {
  try {
    if (token) localStorage.setItem(TOKEN_KEY, token)
    else localStorage.removeItem(TOKEN_KEY)
  } catch {
    // ignore storage failures
  }
}

export class ApiError extends Error {
  status: number
  code: string

  constructor(status: number, code: string, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

export async function api<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers)
  const token = getApiToken()
  const user = getDevUser()
  if (token) headers.set('Authorization', 'Bearer ' + token)
  else if (user) headers.set('X-KB-Dev-User', user)
  if (init.body && !headers.has('Content-Type')) headers.set('Content-Type', 'application/json')
  let response: Response
  try {
    response = await fetch(path, { ...init, headers })
  } catch {
    throw new ApiError(0, 'network_error', '无法连接知识库服务，请检查服务是否在运行。')
  }
  const text = await response.text()
  let data: unknown = null
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      data = null
    }
  }
  if (!response.ok) {
    const body = data as { error?: { code?: string; message?: string } } | null
    throw new ApiError(
      response.status,
      body?.error?.code ?? 'request_failed',
      body?.error?.message ?? `请求失败（HTTP ${response.status}）`,
    )
  }
  return data as T
}

export function errorMessage(error: unknown): string {
  if (error instanceof Error) return error.message
  return '发生未知错误'
}
