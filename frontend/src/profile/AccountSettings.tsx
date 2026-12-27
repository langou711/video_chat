import { useRef, useState, type FormEvent } from 'react'
import type { AccountChange, AccountChangeResult } from './account'
import type { PublicProfile } from './profile'

type Mode = AccountChange['kind']

export function AccountSettings({ profile, busy, onSave }: {
  profile?: PublicProfile | null
  busy: boolean
  onSave: (change: AccountChange) => Promise<AccountChangeResult>
}) {
  const [mode, setMode] = useState<Mode>('name')
  const [result, setResult] = useState<AccountChangeResult | null>(null)
  const submitting = useRef(false)

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy || submitting.current) return

    const form = new FormData(event.currentTarget)
    const read = (name: string) => String(form.get(name) ?? '')
    let change: AccountChange
    if (mode === 'name') {
      change = { kind: mode, new_username: read('new_username') }
    } else if (mode === 'bio') {
      change = { kind: mode, bio: read('bio') }
    } else {
      change = {
        kind: mode,
        username: read('username'),
        old_password: read('old_password'),
        new_password: read('new_password'),
        confirm_password: read('confirm_password'),
      }
      if (change.new_password !== change.confirm_password) {
        setResult({ ok: false, error: '两次输入的新密码不一致。' })
        return
      }
    }

    submitting.current = true
    setResult(null)
    try {
      setResult(await onSave(change))
    } finally {
      submitting.current = false
    }
  }

  return (
    <details className="account-settings">
      <summary>账号设置</summary>
      <label>
        修改项目
        <select value={mode} disabled={busy} onChange={(event) => {
          setMode(event.currentTarget.value as Mode)
          setResult(null)
        }}>
          <option value="name">修改用户名</option>
          <option value="bio">修改简介</option>
          <option value="password">修改密码</option>
        </select>
      </label>
      <form key={mode} onSubmit={handleSubmit}>
        {mode === 'name' && (
          <label>
            新用户名
            <input name="new_username" defaultValue={profile?.username} autoComplete="username" required />
          </label>
        )}
        {mode === 'bio' && (
          <label>
            简介（留空可清除）
            <textarea name="bio" rows={3} defaultValue={profile?.bio} />
          </label>
        )}
        {mode === 'password' && (
          <>
            <label>
              当前用户名
              <input name="username" defaultValue={profile?.username} autoComplete="username" required />
            </label>
            <label>
              旧密码
              <input name="old_password" type="password" autoComplete="current-password" required />
            </label>
            <label>
              新密码
              <input name="new_password" type="password" autoComplete="new-password" required />
            </label>
            <label>
              确认新密码
              <input name="confirm_password" type="password" autoComplete="new-password" required />
            </label>
          </>
        )}
        {result && (result.ok
          ? <p className="match-status" role="status">{result.message}</p>
          : <p className="error" role="alert">{result.error}</p>)}
        <button type="submit" disabled={busy}>保存</button>
      </form>
    </details>
  )
}
