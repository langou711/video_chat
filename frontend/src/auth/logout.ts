const logoutTimeoutMs = 10_000

export async function logout(accessToken: string, request: AbortController): Promise<boolean> {
  const timeout = window.setTimeout(() => request.abort(), logoutTimeoutMs)
  try {
    const response = await fetch('/user/logout', {
      method: 'POST',
      headers: { Authorization: `Bearer ${accessToken}` },
      signal: request.signal,
    })
    return response.status === 200 || response.status === 401
  } catch {
    return false
  } finally {
    window.clearTimeout(timeout)
  }
}
