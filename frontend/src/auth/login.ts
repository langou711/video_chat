import { readSessionTokens, type SessionTokens } from './session'

type LoginCredentials = {
  username: string
  password: string
}

type LoginResult = { tokens: SessionTokens } | { error: string }

const timeoutMs = 10_000
const retryMessage = '暂时无法登录，请稍后重试。'

export async function login(credentials: LoginCredentials, request: AbortController): Promise<LoginResult> {
  const timeout = window.setTimeout(() => request.abort(), timeoutMs)
  try {
    const response = await fetch('/user/login', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(credentials),
      signal: request.signal,
    })
    const data: unknown = await response.json()

    if (response.status === 200) {
      const tokens = readSessionTokens(data)
      if (tokens) return { tokens }
    } else if (!response.ok && typeof data === 'object' && data !== null &&
        'message' in data && typeof data.message === 'string' && data.message.trim()) {
      return { error: data.message }
    }
  } catch {
    return { error: retryMessage }
  } finally {
    window.clearTimeout(timeout)
  }

  return { error: retryMessage }
}
