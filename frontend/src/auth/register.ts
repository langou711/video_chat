type Registration = {
  username: string
  password: string
  confirm_password: string
}

type RegistrationResult = { ok: true } | { ok: false; error: string }

const timeoutMs = 10_000
const retryMessage = '暂时无法注册，请稍后重试。'

export async function register(
  credentials: Registration,
  request: AbortController,
): Promise<RegistrationResult> {
  const timeout = window.setTimeout(() => request.abort(), timeoutMs)
  try {
    const response = await fetch('/user/register', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(credentials),
      signal: request.signal,
    })
    if (response.status === 201) return { ok: true }

    if (!response.ok) {
      const data: unknown = await response.json()
      if (typeof data === 'object' && data !== null && 'message' in data &&
          typeof data.message === 'string' && data.message.trim() !== '') {
        return { ok: false, error: data.message }
      }
    }
  } catch {
    return { ok: false, error: retryMessage }
  } finally {
    window.clearTimeout(timeout)
  }

  return { ok: false, error: retryMessage }
}
