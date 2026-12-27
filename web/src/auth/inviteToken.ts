// A link is /invitation#token. The token is read at once and kept in memory only: the address bar
// and the history lose it, and a fragment is never sent to the server.
import { useSyncExternalStore } from 'react'

let token = ''
const listeners = new Set<() => void>()

function take() {
  if (location.pathname !== '/invitation' || !location.hash) return
  token = location.hash.slice(1)
  history.replaceState(null, '', '/invitation')
  listeners.forEach((listener) => listener())
}

take()
// A second link pasted in the same tab changes the fragment only.
addEventListener('hashchange', take)

export const useInviteToken = () =>
  useSyncExternalStore(
    (listener) => {
      listeners.add(listener)
      return () => listeners.delete(listener)
    },
    () => token,
  )
