import './styles.css'
import { QueryClientProvider } from '@tanstack/react-query'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router'
import { useLocale } from './i18n'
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
      </BrowserRouter>
    </QueryClientProvider>
  </StrictMode>
}

createRoot(document.getElementById('root')!).render(<Root />)
