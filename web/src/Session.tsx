import { compactId } from './displayText'
import { QueryClientProvider, useQuery, useQueryClient } from '@tanstack/react-query'
import type { QueryClient } from '@tanstack/react-query'
import { LockKeyhole, LogOut } from 'lucide-react'
import { useCallback, useEffect, useLayoutEffect, useState } from 'react'
import type { FormEvent, ReactNode } from 'react'
import { activateBrowserSession, ApiError, api, loadBrowserSession, logoutBrowserSession, setBearerToken } from './api'
import type { NamedSession, SessionStatus } from './api'
import { App } from './App'
import { LdapLoginForm, LoginPage } from './LoginPage'
import { createQueryClient } from './queryClient'
import { queries } from './queries'
import { LoadError, Loading, Notice } from './ui'
import { live, t } from './i18n'

const sessionKey = ['browser-session'] as const

export function Session() {
  const client = useQueryClient()
  const [expired, setExpired] = useState(false)
  const session = useQuery({
    queryKey: sessionKey,
    queryFn: ({ signal }) => loadBrowserSession(signal),
    staleTime: Infinity,
  })

  const endSession = useCallback((expired: boolean) => {
    setExpired(expired)
    client.setQueryData<SessionStatus>(sessionKey, { mode: 'ldap' })
  }, [client])

  function startSession(session: NamedSession) {
    setExpired(false)
    client.setQueryData<SessionStatus>(sessionKey, (): SessionStatus => ({ mode: 'ldap', session }))
  }

  if (session.isPending) return <SessionLoading />
  if (session.isError) return <LoginPage description={t('shell.yourSignInStatusCouldnt')}>
    <LoadError error={session.error} retry={() => void session.refetch()} />
  </LoginPage>
  if (session.data.mode === 'development') return <DevelopmentSession />
  if (session.data.session) return <NamedWorkspace session={session.data.session} endSession={endSession} />

  return <LoginPage description={t('shell.signInWithYourCompany')}>
    {expired ? <Notice tone="warning">{t('shell.yourSessionHasExpiredSign')}</Notice> : null}
    <LdapLoginForm onLogin={startSession} />
  </LoginPage>
}

function NamedWorkspace({ session, endSession }: { session: NamedSession; endSession: (expired: boolean) => void }) {
  const [active, setActive] = useState<{ session: NamedSession; client: QueryClient; dispose: () => void }>()
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<ReactNode>()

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
    setError(undefined)
    try {
      await logoutBrowserSession()
      active.dispose()
      endSession(false)
    } catch (error) {
      if (!(error instanceof ApiError && error.status === 401)) {
        setError(live(() => error instanceof Error ? error.message : t('shell.signOutFailedTryAgain')))
      }
    } finally {
      setPending(false)
    }
  }

  if (active?.session !== session) return <SessionLoading />
  const name = session.user.displayName || session.user.email || session.user.id
  return <QueryClientProvider client={active.client}>
    <App userId={session.user.id} account={<div className="session-account">
      <span className="session-name" role="group" aria-label={t('shell.signedInIdentity')} title={name}>{compactId(name)}</span>
      <SignOutButton signOut={() => void signOut()} pending={pending} />
      {error ? <Notice tone="danger">{error}</Notice> : null}
    </div>} />
  </QueryClientProvider>
}

function DevelopmentSession() {
  const [client, setClient] = useState<QueryClient>()
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<ReactNode>()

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
    setError(undefined)
    setBearerToken(token)
    try {
      const workspaces = await api.workspaces()
      const client = createQueryClient()
      client.setQueryData(queries.workspaces().queryKey, workspaces)
      setClient(client)
    } catch (error) {
      setBearerToken('')
      setError(live(() => error instanceof ApiError && [401, 403].includes(error.status)
        ? t('shell.tokenIsInvalidOrDevelopment')
        : error instanceof Error ? error.message : t('shell.signInFailedTryAgainLater')))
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

  return <LoginPage description={t('shell.useDevelopmentAdminTokenConfigured')}>
    <form className="form" onSubmit={(event) => void submit(event)}>
      <label>{t('shell.developmentAdminToken')}<input type="password" name="token" required autoComplete="off" /></label>
      {error ? <Notice tone="danger">{error}</Notice> : null}
      <button className="button primary" disabled={pending}>
        <LockKeyhole size={16} aria-hidden="true" />{pending ? t('shell.verifying') : t('shell.signIn')}
      </button>
    </form>
  </LoginPage>
}

function SessionLoading() {
  return <main className="standalone"><Loading label={t('shell.checkingSignInStatus')} /></main>
}

function SignOutButton({ signOut, pending = false }: { signOut: () => void; pending?: boolean }) {
  return <button className="button quiet" type="button" onClick={signOut} disabled={pending}>
    <LogOut size={16} aria-hidden="true" />{pending ? t('shell.signingOut') : t('shell.signOut')}
  </button>
}
