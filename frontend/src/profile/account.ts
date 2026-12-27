export type AccountChange =
  | { kind: 'name'; new_username: string }
  | { kind: 'bio'; bio: string }
  | { kind: 'password'; username: string; old_password: string; new_password: string; confirm_password: string }

export type AccountChangeResult = { ok: true; message: string } | { ok: false; error: string }

const endpoints = {
  name: '/user/changename',
  bio: '/user/changebio',
  password: '/user/changepassword',
}

export async function changeAccount(change: AccountChange, accessToken: string | null, signal: AbortSignal):
  Promise<AccountChangeResult> {
  const retryMessage = '暂时无法保存，请稍后重试。'
  const { kind, ...body } = change
  const headers: Record<string, string> = { 'Content-Type': 'application/json' }
  if (accessToken !== null) headers.Authorization = `Bearer ${accessToken}`

  try {
    const response = await fetch(endpoints[kind], {
      method: 'POST',
      headers,
      body: JSON.stringify(body),
      signal: AbortSignal.any([signal, AbortSignal.timeout(10_000)]),
    })
    const data: unknown = await response.json().catch(() => null)
    const message = typeof data === 'object' && data !== null && 'message' in data &&
      typeof data.message === 'string' && data.message.trim() ? data.message : undefined

    if (response.status === 200) return { ok: true, message: message ?? '修改成功。' }
    return { ok: false, error: message ?? retryMessage }
  } catch {
    return { ok: false, error: retryMessage }
  }
}
