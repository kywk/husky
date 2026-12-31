import '../src/styles.css'
import './preview.css'
import { QueryClientProvider } from '@tanstack/react-query'
import { createRoot } from 'react-dom/client'
import { useEffect } from 'react'
import { HashRouter, useLocation } from 'react-router'
import { App } from '../src/App'
import { useLocale } from '../src/i18n'
import { LoginPage } from '../src/LoginPage'
import { PageErrorBoundary } from '../src/PageErrorBoundary'
import { createQueryClient } from '../src/queryClient'
import { preview, role, roles, selectRole } from './transport'
import '../src/dogstack.css'
import { demo as t } from './text'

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
  useLocale()
  if (!role) return <LoginPage description={t.chooseSyntheticIdentityToEnter}>
    <div className="form">
      {roles.map(name => <button key={name} className="button primary" onClick={() => selectRole(name)}>
        {t.signInAs(t.roles[name])}
      </button>)}
    </div>
  </LoginPage>

  const logout = () => selectRole(null)
  return <QueryClientProvider client={queryClient}>
    <HashRouter>
      {preview && <PreviewRoute />}
      <aside className="demo-note" aria-label={t.aboutThisDemo}>
        <span>{t.syntheticDataNeverConnectsOr(t.roles[role])}</span>
        {!preview && <button onClick={logout}>{t.switchIdentity}</button>}
      </aside>
      <App userId={'demo-' + role} account={<div className="session-account">
        <span className="session-name">{t.demo(t.roles[role])}</span>
        <button className="button quiet" onClick={logout}>{t.signOut}</button>
      </div>} />
    </HashRouter>
  </QueryClientProvider>
}

createRoot(document.getElementById('root')!).render(<PageErrorBoundary><Demo /></PageErrorBoundary>)
