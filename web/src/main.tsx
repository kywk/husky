import './styles.css'
import { QueryClientProvider } from '@tanstack/react-query'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router'
import { LanguageNotice } from './DisplayPrefs'
import { i18n, useLocale } from './i18n'
import { PageErrorBoundary } from './PageErrorBoundary'
import { createQueryClient } from './queryClient'
import { Session } from './Session'
import './dogstack.css'

const client = createQueryClient()

/** 語言切換時由根層重新渲染整棵畫面，不重新掛載。 */
function Root() {
  useLocale()
  return <StrictMode>
    <QueryClientProvider client={client}>
      <BrowserRouter basename={import.meta.env.BASE_URL}>
        <PageErrorBoundary>
          <Session />
        </PageErrorBoundary>
        <LanguageNotice />
      </BrowserRouter>
    </QueryClientProvider>
  </StrictMode>
}

// 語言包就緒後才顯示，避免閃過其他語言。
void i18n.start().then(() => createRoot(document.getElementById('root')!).render(<Root />))
