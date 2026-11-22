import { useState } from 'react'
import { LoginForm } from './auth/LoginForm'
import { RegisterForm } from './auth/RegisterForm'
import { MatchPanel } from './match/MatchPanel'
import { readUserId } from './profile/profile'

type Screen =
  | { session: { accessToken: string; userId: string | null } }
  | { session: null; form: 'login'; loginError?: string; notice?: string }
  | { session: null; form: 'register' }

export function App() {
  const [screen, setScreen] = useState<Screen>({ session: null, form: 'login' })
  const session = screen.session

  function returnToLogin(loginError = '') {
    setScreen((current) => current.session === session ? { session: null, form: 'login', loginError } : current)
  }

  function changeScreen(next: Screen) {
    setScreen((current) => current === screen ? next : current)
  }

  if (screen.session === null) {
    return (
      <main className="page">
        {screen.form === 'register' ? (
          <RegisterForm
            onBack={() => changeScreen({ session: null, form: 'login' })}
            onRegistered={() => changeScreen({ session: null, form: 'login', notice: '注册成功，请登录。' })}
          />
        ) : (
          <LoginForm
            onLogin={(accessToken) => changeScreen({ session: { accessToken, userId: readUserId(accessToken) } })}
            onRegister={() => changeScreen({ session: null, form: 'register' })}
            initialError={screen.loginError ?? ''}
            notice={screen.notice}
          />
        )}
      </main>
    )
  }

  return (
    <main className="page signed-in">
      <MatchPanel
        accessToken={screen.session.accessToken}
        userId={screen.session.userId}
        onReturnToLogin={returnToLogin}
      />
    </main>
  )
}
