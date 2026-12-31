import '../src/styles.css'
import './preview.css'
import { QueryClientProvider } from '@tanstack/react-query'
import { createRoot } from 'react-dom/client'
import { useEffect } from 'react'
import { HashRouter, useLocation } from 'react-router'
import { App } from '../src/App'
import { LanguageNotice } from '../src/DisplayPrefs'
import { i18n, t, useLocale } from '../src/i18n'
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
  useLocale()
  if (!role) return <LoginPage description={t('demo.chooseSyntheticIdentityToEnter')}>
    <div className="form">
      {roles.map(name => <button key={name} className="button primary" onClick={() => selectRole(name)}>
        {t('demo.signInAs', { name: t(`demo.roles.${name}`) })}
      </button>)}
    </div>
  </LoginPage>

  const logout = () => selectRole(null)
  return <QueryClientProvider client={queryClient}>
    <HashRouter>
      {preview && <PreviewRoute />}
      <aside className="demo-note" aria-label={t('demo.aboutThisDemo')}>
        <span>{t('demo.syntheticDataNeverConnectsOr', { role: t(`demo.roles.${role}`) })}</span>
        {!preview && <button onClick={logout}>{t('demo.switchIdentity')}</button>}
      </aside>
      <App userId={'demo-' + role} account={<div className="session-account">
        <span className="session-name">{t('demo.demo', { role: t(`demo.roles.${role}`) })}</span>
        <button className="button quiet" onClick={logout}>{t('demo.signOut')}</button>
      </div>} />
    </HashRouter>
  </QueryClientProvider>
}

void i18n.start().then(() => createRoot(document.getElementById('root')!).render(<PageErrorBoundary><Demo /><LanguageNotice /></PageErrorBoundary>))
