import { useEffect, useRef, useState, type FormEvent } from 'react'
import { register } from './register'

export function RegisterForm({ onBack, onRegistered }: {
  onBack: () => void
  onRegistered: () => void
}) {
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState('')
  const request = useRef<AbortController | null>(null)

  useEffect(() => () => {
    const pending = request.current
    request.current = null
    pending?.abort()
  }, [])

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (request.current) return

    const form = new FormData(event.currentTarget)
    const pending = new AbortController()
    request.current = pending
    setSubmitting(true)
    setError('')

    const result = await register({
      username: String(form.get('username')),
      password: String(form.get('password')),
      confirm_password: String(form.get('confirm_password')),
    }, pending)
    if (request.current !== pending) return

    if (result.ok) {
      onRegistered()
    } else {
      request.current = null
      setError(result.error)
      setSubmitting(false)
    }
  }

  return (
    <section className="panel" aria-labelledby="register-title">
      <header>
        <p className="product-name">随机视频聊天</p>
        <h1 id="register-title">注册</h1>
      </header>
      <form onSubmit={handleSubmit}>
        <label>
          用户名
          <input name="username" autoComplete="username" required />
        </label>
        <label>
          密码
          <input name="password" type="password" autoComplete="new-password" required />
        </label>
        <label>
          确认密码
          <input name="confirm_password" type="password" autoComplete="new-password" required />
        </label>
        {error && <p className="error" role="alert">{error}</p>}
        <button type="submit" disabled={submitting}>
          {submitting ? '注册中…' : '注册'}
        </button>
        <button type="button" className="form-switch" onClick={onBack}>返回登录</button>
      </form>
    </section>
  )
}
