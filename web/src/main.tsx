// First: it takes the token out of the address before anything else happens.
import './auth/inviteToken'
import { QueryCache, QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { ApiError } from './api/client'
import { keptFor } from './api/client'
import { App } from './App'
import { meQuery } from './auth/session'
import { initI18n, short, unreadable } from './i18n'
import './styles/base.css'
import './styles/fonts.css'
import './styles/screens.css'
import './styles/looks.css'
import { loadFont, paintBrowser } from './theme'
import { ToastProvider } from './ui/Toast'

try {
  await initI18n()
} catch (failure) {
  document.getElementById('root')!.textContent = unreadable[short(navigator.language)] ?? unreadable.fr
  throw failure
}
loadFont()
paintBrowser()

// A page restored from the back cache could show what a signed-out person saw.
addEventListener('pageshow', (event) => event.persisted && location.reload())

const queries: QueryClient = new QueryClient({
  // Something that is gone may be a family one was removed from: ask who this is again.
  queryCache: new QueryCache({
    onError: (error, query) => {
      if (error instanceof ApiError && error.status === 404 && query.queryKey[0] !== 'me') {
        void queries.invalidateQueries({ queryKey: meQuery.queryKey })
      }
    },
  }),
  // `always`: offline, a request must fail and say so, not wait. The client retries by itself.
  // Kept for hours: without network, what was read stays on screen.
  defaultOptions: { queries: { networkMode: 'always', retry: false, gcTime: keptFor }, mutations: { networkMode: 'always' } },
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
