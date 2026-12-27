// First: it takes the token out of the address before anything else happens.
import './auth/inviteToken'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { App } from './App'
import { initI18n } from './i18n'
import './styles/base.css'
import './styles/screens.css'
import { ToastProvider } from './ui/Toast'

initI18n()

// A page restored from the back cache could show what a signed-out person saw.
addEventListener('pageshow', (event) => event.persisted && location.reload())

const queries = new QueryClient({
  // `always`: offline, a request must fail and say so, not wait. The client retries by itself.
  defaultOptions: { queries: { networkMode: 'always', retry: false }, mutations: { networkMode: 'always' } },
})

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queries}>
      <ToastProvider>
        <App />
      </ToastProvider>
    </QueryClientProvider>
  </StrictMode>,
)
