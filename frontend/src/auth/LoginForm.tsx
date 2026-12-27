import { useEffect, useRef, useState, type FormEvent } from 'react'
import { login } from './login'
import type { SessionTokens } from './session'

export function LoginForm({ onLogin, onRegister, initialError, notice }: {
  onLogin: (tokens: SessionTokens) => void
  onRegister: () => void
  initialError: string
  notice?: string
}) {
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState(initialError)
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

    const result = await login({
      username: String(form.get('username')),
      password: String(form.get('password')),
    }, pending)
    if (request.current !== pending) return

    if ('tokens' in result) {
      onLogin(result.tokens)
    } else {
      request.current = null
      setError(result.error)
      setSubmitting(false)
    }
  }

  return (
    <section className="panel" aria-labelledby="login-title">
      <header>
        <p className="product-name">随机视频聊天</p>
        <h1 id="login-title">登录</h1>
      </header>
      <form onSubmit={handleSubmit}>
        {notice && <p className="match-status" role="status">{notice}</p>}
        <label>
          用户名
          <input name="username" autoComplete="username" required />
        </label>
        <label>
          密码
          <input name="password" type="password" autoComplete="current-password" required />
        </label>
        {error && <p className="error" role="alert">{error}</p>}
        <button type="submit" disabled={submitting}>
          {submitting ? '登录中…' : '登录'}
        </button>
        <button type="button" className="form-switch" onClick={onRegister}>注册</button>
      </form>
    </section>
  )
}
