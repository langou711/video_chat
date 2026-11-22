export type PublicProfile = {
  username: string
  bio: string
}

export function readUserId(accessToken: string): string | null {
  const parts = accessToken.split('.')
  if (parts.length !== 3) return null

  try {
    const base64 = parts[1].replaceAll('-', '+').replaceAll('_', '/')
    const bytes = Uint8Array.from(atob(base64), (character) => character.charCodeAt(0))
    const claims: unknown = JSON.parse(new TextDecoder().decode(bytes))

    // The subject is a lookup ID for the public profile endpoint.
    if (typeof claims === 'object' && claims !== null && 'sub' in claims &&
        typeof claims.sub === 'string' && /^[1-9][0-9]*$/.test(claims.sub)) {
      return claims.sub
    }
  } catch {
    return null
  }

  return null
}

export async function loadProfile(userId: string, signal: AbortSignal): Promise<PublicProfile | null> {
  try {
    const response = await fetch(`/user/info/${userId}`, { signal })
    if (!response.ok) return null

    const data: unknown = await response.json()
    if (typeof data === 'object' && data !== null &&
        'username' in data && typeof data.username === 'string' && data.username !== '' &&
        'bio' in data && typeof data.bio === 'string') {
      return { username: data.username, bio: data.bio }
    }
  } catch {
    return null
  }

  return null
}
