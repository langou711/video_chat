export type SessionTokens = {
  accessToken: string
  refreshToken: string
  refreshAt: number
}

export function readSessionTokens(data: unknown): SessionTokens | null {
  if (typeof data !== 'object' || data === null ||
      !('access_token' in data) || typeof data.access_token !== 'string' || !data.access_token.trim() ||
      !('refresh_token' in data) || typeof data.refresh_token !== 'string' || !data.refresh_token.trim() ||
      !('expires_in' in data) || typeof data.expires_in !== 'number' ||
      !Number.isSafeInteger(data.expires_in) || data.expires_in <= 0) return null

  const leadTime = Math.min(60, data.expires_in / 2)
  return {
    accessToken: data.access_token,
    refreshToken: data.refresh_token,
    refreshAt: Date.now() + (data.expires_in - leadTime) * 1000,
  }
}

export async function refreshSession(userId: string | null, refreshToken: string, signal: AbortSignal):
  Promise<{ tokens: SessionTokens } | { expired: true } | { error: string }> {
  const retryMessage = '暂时无法续期，请稍后重试。'
  if (userId === null || !/^[1-9][0-9]*$/.test(userId)) return { expired: true }

  try {
    const response = await fetch('/user/refresh', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      // The API requires a JSON number; preserve uint64 IDs without converting to a JS number.
      body: `{"id":${userId},"refresh_token":${JSON.stringify(refreshToken)}}`,
      signal: AbortSignal.any([signal, AbortSignal.timeout(10_000)]),
    })
    if (response.status === 400 || response.status === 401) return { expired: true }
    if (response.status === 200) {
      const tokens = readSessionTokens(await response.json())
      if (tokens) return { tokens }
    }
  } catch {
    return { error: retryMessage }
  }

  return { error: retryMessage }
}
