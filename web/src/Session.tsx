import { compactId } from './displayText'
import { QueryClientProvider, useQuery, useQueryClient } from '@tanstack/react-query'
import type { QueryClient } from '@tanstack/react-query'
import { ArrowRight, LockKeyhole, LogOut } from 'lucide-react'
import { useCallback, useEffect, useLayoutEffect, useState } from 'react'
import type { FormEvent } from 'react'
import { useHref, useLocation } from 'react-router'
import { activateBrowserSession, ApiError, api, loadBrowserSession, logoutBrowserSession, setBearerToken } from './api'
import type { NamedSession, SessionStatus } from './api'
import { App } from './App'
import { LoginPage } from './LoginPage'
import { createQueryClient } from './queryClient'
import { queries } from './queries'
import { LoadError, Loading, Notice } from './ui'

const sessionKey = ['browser-session'] as const

export function Session() {
  const client = useQueryClient()
  const [ended, setEnded] = useState<{ expired: boolean; redirectTo?: string }>()
  const returnTo = useHref(useLocation())
  const loginURL = useHref({ pathname: '/auth/login', search: new URLSearchParams({ returnTo }).toString() })
  const session = useQuery({
    queryKey: sessionKey,
    queryFn: ({ signal }) => loadBrowserSession(signal),
    staleTime: Infinity,
  })

  const endSession = useCallback((expired: boolean, redirectTo?: string) => {
    setEnded({ expired, redirectTo })
    client.setQueryData<SessionStatus>(sessionKey, { mode: 'oidc' })
  }, [client])

  useEffect(() => {
    if (ended?.redirectTo) window.location.assign(ended.redirectTo)
  }, [ended])

  if (session.isPending) return <SessionLoading />
  if (session.isError) return <LoginPage description="無法確認登入狀態。">
    <LoadError error={session.error} retry={() => void session.refetch()} />
  </LoginPage>
  if (session.data.mode === 'development') return <DevelopmentSession />
  if (session.data.session && !ended) return <NamedWorkspace session={session.data.session} endSession={endSession} />

  return <LoginPage description="前往組織的身分服務，使用團隊帳號登入。">
    {ended?.expired ? <Notice tone="warning">登入已失效，請重新登入。</Notice> : null}
    <a className="button primary" href={loginURL}>
      使用 SSO 登入<ArrowRight size={18} aria-hidden="true" />
    </a>
  </LoginPage>
}

function NamedWorkspace({ session, endSession }: { session: NamedSession; endSession: (expired: boolean, redirectTo?: string) => void }) {
  const [active, setActive] = useState<{ session: NamedSession; client: QueryClient; dispose: () => void }>()
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')

  useLayoutEffect(() => {
    const remaining = Date.parse(session.expiresAt) - Date.now()
    if (remaining <= 0) {
      endSession(true)
      return
    }
    const client = createQueryClient()
    const deactivate = activateBrowserSession(session.csrfToken, expire, session.user.id)
    const timeout = window.setTimeout(expire, remaining)
    function expire() {
      dispose()
      endSession(true)
    }
    function dispose() {
      window.clearTimeout(timeout)
      deactivate()
      client.clear()
    }
    setActive({ session, client, dispose })
    return dispose
  }, [session, endSession])

  async function signOut() {
    if (pending || !active) return
    setPending(true)
    setError('')
    try {
      const redirectTo = await logoutBrowserSession()
      active.dispose()
      endSession(false, redirectTo)
    } catch (error) {
      if (!(error instanceof ApiError && error.status === 401)) {
        setError(error instanceof Error ? error.message : '登出失敗，請重試。')
      }
    } finally {
      setPending(false)
    }
  }

  if (active?.session !== session) return <SessionLoading />
  const name = session.user.displayName || session.user.email || session.user.id
  return <QueryClientProvider client={active.client}>
    <App userId={session.user.id} account={<div className="session-account">
      <span className="session-name" role="group" aria-label="登入身分" title={name}>{compactId(name)}</span>
      <SignOutButton signOut={() => void signOut()} pending={pending} />
      {error ? <Notice tone="danger">{error}</Notice> : null}
    </div>} />
  </QueryClientProvider>
}

function DevelopmentSession() {
  const [client, setClient] = useState<QueryClient>()
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    if (!client) return
    return () => {
      setBearerToken('')
      client.clear()
    }
  }, [client])

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const token = String(new FormData(event.currentTarget).get('token') ?? '').trim()
    if (!token || pending) return
    setPending(true)
    setError('')
    setBearerToken(token)
    try {
      const workspaces = await api.workspaces()
      const client = createQueryClient()
      client.setQueryData(queries.workspaces().queryKey, workspaces)
      setClient(client)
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
    client?.clear()
    setClient(undefined)
  }

  if (client) return <QueryClientProvider client={client}>
    <App account={<SignOutButton signOut={signOut} />} />
  </QueryClientProvider>

  return <LoginPage description="使用 Husky 服務配置的開發管理員 Token。">
    <form className="form" onSubmit={(event) => void submit(event)}>
      <label>開發管理員 Token<input type="password" name="token" required autoComplete="off" /></label>
      {error ? <Notice tone="danger">{error}</Notice> : null}
      <button className="button primary" disabled={pending}>
        <LockKeyhole size={16} aria-hidden="true" />{pending ? '驗證中…' : '登入'}
      </button>
    </form>
  </LoginPage>
}

function SessionLoading() {
  return <main className="standalone"><Loading label="確認登入狀態…" /></main>
}

function SignOutButton({ signOut, pending = false }: { signOut: () => void; pending?: boolean }) {
  return <button className="button quiet" type="button" onClick={signOut} disabled={pending}>
    <LogOut size={16} aria-hidden="true" />{pending ? '登出中…' : '登出'}
  </button>
}
