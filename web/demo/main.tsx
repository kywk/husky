import '../src/styles.css'
import './preview.css'
import { QueryClientProvider } from '@tanstack/react-query'
import { createRoot } from 'react-dom/client'
import { useEffect } from 'react'
import { HashRouter, useLocation } from 'react-router'
import { App } from '../src/App'
import { LoginPage } from '../src/LoginPage'
import { PageErrorBoundary } from '../src/PageErrorBoundary'
import { createQueryClient } from '../src/queryClient'
import { preview, role, roles, selectRole } from './transport'
import '../src/dogstack.css'

if (preview) document.body.classList.add('preview')

function PreviewRoute() {
  const { pathname } = useLocation()
  useEffect(() => {
    window.parent.postMessage({ huskyPath: pathname }, location.origin)
  }, [pathname])
  return null
}

const queryClient = createQueryClient()

function Demo() {
  if (!role) return <LoginPage description="選擇合成身分進入展示工作區。無須帳密，請勿輸入真實資料。">
    <div className="form">
      {roles.map(name => <button key={name} className="button primary" onClick={() => selectRole(name)}>
        以{name}身分登入
      </button>)}
    </div>
  </LoginPage>

  const logout = () => selectRole(null)
  return <QueryClientProvider client={queryClient}>
    <HashRouter>
      {preview && <PreviewRoute />}
      <aside className="demo-note" aria-label="展示說明">
        <span>合成資料 · {role} · 不連線或執行部署 · 重整即重設變更</span>
        {!preview && <button onClick={logout}>切換身分</button>}
      </aside>
      <App userId={'demo-' + role} account={<div className="session-account">
        <span className="session-name">展示 · {role}</span>
        <button className="button quiet" onClick={logout}>登出</button>
      </div>} />
    </HashRouter>
  </QueryClientProvider>
}

createRoot(document.getElementById('root')!).render(<PageErrorBoundary><Demo /></PageErrorBoundary>)
