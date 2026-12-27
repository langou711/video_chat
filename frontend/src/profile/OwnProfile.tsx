import { useEffect, useState } from 'react'
import { AccountSettings } from './AccountSettings'
import type { AccountChange, AccountChangeResult } from './account'
import { loadProfile, type PublicProfile } from './profile'

const profileTimeoutMs = 10_000

export function OwnProfile({ userId, busy, onSave }: {
  userId: string | null
  busy: boolean
  onSave: (change: AccountChange) => Promise<AccountChangeResult>
}) {
  // undefined represents a pending request, and null represents a failed one.
  const [profile, setProfile] = useState<PublicProfile | null>()
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    if (userId === null) return

    const request = new AbortController()
    const timeout = window.setTimeout(() => {
      request.abort()
      setProfile(null)
    }, profileTimeoutMs)

    void loadProfile(userId, request.signal).then((result) => {
      window.clearTimeout(timeout)
      if (!request.signal.aborted) setProfile(result)
    })

    return () => {
      window.clearTimeout(timeout)
      request.abort()
    }
  }, [userId, attempt])

  function retry() {
    setProfile(undefined)
    setAttempt((current) => current + 1)
  }

  async function save(change: AccountChange) {
    const result = await onSave(change)
    if (result.ok && change.kind !== 'password') setAttempt((current) => current + 1)
    return result
  }

  return (
    <div className="own-profile">
      {userId === null ? (
        <p className="error" role="alert">无法读取账号资料，请重新登录。</p>
      ) : profile === undefined ? (
        <p className="match-status" role="status">资料加载中…</p>
      ) : profile === null ? (
        <>
          <p className="error" role="alert">资料加载失败。</p>
          <button type="button" onClick={retry}>重试加载资料</button>
        </>
      ) : (
        <>
          <strong>{profile.username}</strong>
          {profile.bio.trim() !== '' && <p className="profile-bio">{profile.bio}</p>}
        </>
      )}
      <AccountSettings profile={profile} busy={busy} onSave={save} />
    </div>
  )
}
