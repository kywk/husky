import { compactId } from './displayText'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { QueryClient } from '@tanstack/react-query'
import { Boxes, LockKeyhole, LogOut } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import type { FormEvent, ReactNode } from 'react'
import { activateBrowserSession, ApiError, api, loadBrowserSession, logoutBrowserSession, setBearerToken } from './api'
import type { NamedSession, SessionStatus } from './api'
import { App } from './App'
import { queries } from './queries'
import { LoadError, Loading, Notice } from './ui'

const sessionKey = ['browser-session'] as const

function clearWorkspaceData(client: QueryClient) {
  client.removeQueries({ predicate: (query) => query.queryKey[0] !== sessionKey[0] })
  client.getMutationCache().clear()
}

export function Session() {
  const client = useQueryClient()
  const session = useQuery({
    queryKey: sessionKey,
    queryFn: ({ signal }) => loadBrowserSession(signal),
    staleTime: Infinity,
  })

  const endSession = useCallback(() => {
    client.setQueryData<SessionStatus>(sessionKey, { mode: 'oidc' })
    clearWorkspaceData(client)
  }, [client])

  if (session.isPending) return <SessionLoading />
  if (session.isError) return <main className="standalone">
    <LoadError error={session.error} retry={() => void session.refetch()} />
  </main>
  if (session.data.mode === 'development') return <DevelopmentSession />
  if (session.data.session) return <NamedWorkspace session={session.data.session} endSession={endSession} />

  const { pathname, search, hash } = window.location
  const loginURL = import.meta.env.BASE_URL + 'auth/login?' +
    new URLSearchParams({ returnTo: pathname + search + hash })
  return <LoginPanel description="透過組織的身分服務登入。">
    <a className="button primary" href={loginURL}>
      <LockKeyhole size={16} aria-hidden="true" />使用 SSO 登入
    </a>
  </LoginPanel>
}

function NamedWorkspace({ session, endSession }: { session: NamedSession; endSession: () => void }) {
  const [activeSession, setActiveSession] = useState<NamedSession>()
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    const deactivate = activateBrowserSession(session.csrfToken, endSession, session.user.id)
    const remaining = Date.parse(session.expiresAt) - Date.now()
    if (remaining <= 0) {
      deactivate()
      endSession()
      return
    }
    const timeout = window.setTimeout(() => {
      deactivate()
      endSession()
    }, remaining)
    setActiveSession(session)
    return () => {
      window.clearTimeout(timeout)
      deactivate()
    }
  }, [session, endSession])

  async function signOut() {
    if (pending) return
    setPending(true)
    setError('')
    try {
      const redirectTo = await logoutBrowserSession()
      endSession()
      if (redirectTo) window.location.assign(redirectTo)
    } catch (error) {
      if (!(error instanceof ApiError && error.status === 401)) {
        setError(error instanceof Error ? error.message : '登出失敗，請重試。')
      }
    } finally {
      setPending(false)
    }
  }

  if (activeSession !== session) return <SessionLoading />
  return <App account={<div className="session-account">
    <div className="session-actions">
      <span className="session-name" role="group" aria-label="登入身分">
        {compactId(session.user.displayName || session.user.email || session.user.id)}
      </span>
      <SignOutButton signOut={() => void signOut()} pending={pending} />
    </div>
    {error ? <Notice tone="danger">{error}</Notice> : null}
  </div>} />
}

function DevelopmentSession() {
  const client = useQueryClient()
  const [signedIn, setSignedIn] = useState(false)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const token = String(new FormData(event.currentTarget).get('token') ?? '').trim()
    if (!token || pending) return
    setPending(true)
    setError('')
    setBearerToken(token)
    try {
      const workspaces = await api.workspaces()
      client.setQueryData(queries.workspaces().queryKey, workspaces)
      setSignedIn(true)
    } catch (error) {
      setBearerToken('')
      setError(error instanceof ApiError && [401, 403].includes(error.status)
        ? 'Token 無效，或開發管理員尚未啟用。'
        : error instanceof Error ? error.message : '登入失敗，請稍後重試。')
    } finally {
      setPending(false)
    }
  }

  function signOut() {
    setBearerToken('')
    clearWorkspaceData(client)
    setSignedIn(false)
  }

  if (signedIn) return <App account={<SignOutButton signOut={signOut} />} />

  return <LoginPanel description="使用 Husky 服務配置的開發管理員 Token。">
    <form className="form" onSubmit={(event) => void submit(event)}>
      <label>開發管理員 Token<input type="password" name="token" required autoComplete="off" /></label>
      {error ? <Notice tone="danger">{error}</Notice> : null}
      <button className="button primary" disabled={pending}>
        <LockKeyhole size={16} aria-hidden="true" />{pending ? '驗證中…' : '登入'}
      </button>
    </form>
  </LoginPanel>
}

function SessionLoading() {
  return <main className="standalone"><Loading label="確認登入狀態…" /></main>
}

function SignOutButton({ signOut, pending = false }: { signOut: () => void; pending?: boolean }) {
  return <button className="button quiet" type="button" onClick={signOut} disabled={pending}>
    <LogOut size={16} aria-hidden="true" />{pending ? '登出中…' : '登出'}
  </button>
}

function LoginPanel({ description, children }: { description: string; children: ReactNode }) {
  return <main className="login">
    <div className="login-panel">
      <div className="login-brand"><span className="brand-mark" aria-hidden="true"><Boxes size={22} /></span>Husky</div>
      <header className="standalone-heading">
        <h1>登入部署工作台</h1>
        <p>{description}</p>
      </header>
      {children}
    </div>
  </main>
}
