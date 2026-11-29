import { useQueryClient } from '@tanstack/react-query'
import { Boxes, LockKeyhole } from 'lucide-react'
import { useState } from 'react'
import type { FormEvent } from 'react'
import { ApiError, api, setBearerToken } from './api'
import { App } from './App'
import { queries } from './queries'
import { Notice } from './ui'

export function Session() {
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
    client.clear()
    setSignedIn(false)
  }

  if (signedIn) return <App signOut={signOut} />

  return <main className="login">
    <div className="login-panel">
      <div className="login-brand"><span className="brand-mark" aria-hidden="true"><Boxes size={22} /></span>Husky</div>
      <header className="standalone-heading">
        <h1>登入部署工作台</h1>
        <p>使用 Husky 服務配置的開發管理員 Token。</p>
      </header>
      <form className="form" onSubmit={(event) => void submit(event)}>
        <label>開發管理員 Token<input type="password" name="token" required autoComplete="off" /></label>
        {error ? <Notice tone="danger">{error}</Notice> : null}
        <button className="button primary" disabled={pending}>
          <LockKeyhole size={16} aria-hidden="true" />{pending ? '驗證中…' : '登入'}
        </button>
      </form>
    </div>
  </main>
}
