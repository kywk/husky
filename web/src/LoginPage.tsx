import './login.css'
import { LockKeyhole, UserRound, ArrowRight } from 'lucide-react'
import { ApiError, loginBrowserSession } from './api'
import type { NamedSession } from './api'
import { DisplayPrefsButton } from './DisplayPrefs'
import { Notice } from './ui'
import { useEffect, useRef, useState } from 'react'
import type { FormEvent, ReactNode } from 'react'
import illustration from './brand/login-art.webp'

export function LoginPage({ description, children }: { description: string; children: ReactNode }) {
  useEffect(() => { document.title = '登入工作區 · Husky' }, [])

  return <main className="brand-login">
    <DisplayPrefsButton />
    <div className="brand-login-layout">
      <div className="brand-login-visual ds-art">
        <img className="brand-login-art" src={illustration} width={1216} height={790} alt="" />
        <div className="brand-login-name">Husky</div>
        <p className="brand-login-caption">部署與發佈管理</p>
      </div>
      <div className="brand-login-panel">
        <section className="brand-login-actions" aria-labelledby="login-heading">
          <h1 id="login-heading">登入工作區</h1>
          <p>{description}</p>
          {children}
        </section>
      </div>
    </div>
  </main>
}

function loginError(error: unknown) {
  if (error instanceof ApiError) {
    switch (error.code) {
      case 'invalid_request': return '請輸入企業帳號與密碼。'
      case 'invalid_credentials': return '企業帳號或密碼錯誤，請重新輸入。'
      case 'forbidden': return '無法登入 Husky，請聯絡管理員確認存取權限。'
      case 'rate_limited': return '登入嘗試次數過多，請稍後再試。'
      case 'authentication_unavailable': return '企業驗證服務暫時無法使用，請稍後再試。'
    }
  }
  return '登入失敗，請稍後再試。'
}

export function LdapLoginForm({ onLogin }: { onLogin: (session: NamedSession) => void }) {
  const passwordInput = useRef<HTMLInputElement>(null)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending) return
    const form = event.currentTarget
    const data = new FormData(form)
    const username = String(data.get('username') ?? '').trim()
    const password = String(data.get('password') ?? '')
    if (!username || !password) {
      setError('請輸入企業帳號與密碼。')
      return
    }
    setPending(true)
    setError('')
    try {
      onLogin(await loginBrowserSession(username, password))
    } catch (error) {
      if (passwordInput.current) {
        passwordInput.current.value = ''
        passwordInput.current.focus()
      }
      setError(loginError(error))
    } finally {
      setPending(false)
    }
  }

  return <form className="form" method="post" onSubmit={submit}>
    <label>企業帳號<span><UserRound aria-hidden="true" /><input name="username" autoComplete="username" required readOnly={pending} /></span></label>
    <label>密碼<span><LockKeyhole aria-hidden="true" /><input ref={passwordInput} type="password" name="password" autoComplete="current-password" required readOnly={pending} /></span></label>
    {error ? <Notice tone="danger">{error}</Notice> : null}
    <button className="button primary" type="submit" disabled={pending}>
      {pending ? '驗證中…' : '登入'}<ArrowRight size={20} aria-hidden="true" />
    </button>
  </form>
}
