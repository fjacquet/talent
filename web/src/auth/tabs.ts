// Tabs share the session cookie: whoever signs in here is signed in there too.
let channel: BroadcastChannel | undefined

const tabs = () => (typeof BroadcastChannel === 'undefined' ? undefined : (channel ??= new BroadcastChannel('talent')))

export const announceSignIn = () => tabs()?.postMessage('signed-in')

export function onSignInElsewhere(listener: () => void): () => void {
  tabs()?.addEventListener('message', listener)
  return () => tabs()?.removeEventListener('message', listener)
}
