import './login.css'
import { LockKeyhole, UserRound, ArrowRight } from 'lucide-react'
import { ApiError, loginBrowserSession } from './api'
import type { NamedSession } from './api'
import { DisplayPrefsButton } from './DisplayPrefs'
import { Notice } from './ui'
import { useEffect, useRef, useState } from 'react'
import type { FormEvent, ReactNode } from 'react'
import illustration from './brand/login-art.webp'
import { live, t, useLocale } from './i18n'

export function LoginPage({ description, children }: { description: string; children: ReactNode }) {
  const locale = useLocale()
  useEffect(() => { document.title = t('shell.signInToWorkspaceHusky') }, [locale])

  return <main className="brand-login">
    <DisplayPrefsButton />
    <div className="brand-login-layout">
      <div className="brand-login-visual ds-art">
        <img className="brand-login-art" src={illustration} width={1216} height={790} alt="" />
        <div className="brand-login-name">Husky</div>
        <p className="brand-login-caption">{t('shell.deploymentAndReleaseManagement')}</p>
      </div>
      <div className="brand-login-panel">
        <section className="brand-login-actions" aria-labelledby="login-heading">
          <h1 id="login-heading">{t('shell.signInToYourWorkspace')}</h1>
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
      case 'invalid_request': return t('shell.enterYourCompanyAccountAnd')
      case 'invalid_credentials': return t('shell.incorrectAccountOrPasswordTry')
      case 'forbidden': return t('shell.youCantSignInTo')
      case 'rate_limited': return t('shell.tooManySignInAttempts')
      case 'authentication_unavailable': return t('shell.companySignInIsTemporarily')
    }
  }
  return t('shell.signInFailedTryAgain')
}

export function LdapLoginForm({ onLogin }: { onLogin: (session: NamedSession) => void }) {
  const passwordInput = useRef<HTMLInputElement>(null)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<ReactNode>()

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending) return
    const form = event.currentTarget
    const data = new FormData(form)
    const username = String(data.get('username') ?? '').trim()
    const password = String(data.get('password') ?? '')
    if (!username || !password) {
      setError(live(() => t('shell.enterYourCompanyAccountAnd')))
      return
    }
    setPending(true)
    setError(undefined)
    try {
      onLogin(await loginBrowserSession(username, password))
    } catch (error) {
      if (passwordInput.current) {
        passwordInput.current.value = ''
        passwordInput.current.focus()
      }
      setError(live(() => loginError(error)))
    } finally {
      setPending(false)
    }
  }

  return <form className="form" method="post" onSubmit={submit}>
    <label>{t('shell.companyAccount')}<span><UserRound aria-hidden="true" /><input name="username" autoComplete="username" required readOnly={pending} /></span></label>
    <label>{t('shell.password')}<span><LockKeyhole aria-hidden="true" /><input ref={passwordInput} type="password" name="password" autoComplete="current-password" required readOnly={pending} /></span></label>
    {error ? <Notice tone="danger">{error}</Notice> : null}
    <button className="button primary" type="submit" disabled={pending}>
      {pending ? t('shell.verifying') : t('shell.signIn')}<ArrowRight size={20} aria-hidden="true" />
    </button>
  </form>
}
