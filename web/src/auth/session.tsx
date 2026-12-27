import { useQuery, useQueryClient } from '@tanstack/react-query'
import { createContext, useContext, useEffect, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError, onSessionLost } from '../api/client'
import type { components } from '../api/schema'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Dialog } from '../ui/Dialog'
import { AddPasskey } from './AddPasskey'
import { AuthScreen } from './AuthScreen'
import { SignIn, SignInButton } from './SignIn'
import { signOut } from './signOut'

export type Profile = components['schemas']['Profile']
export type Space = components['schemas']['Space']

// Without a profile, a new request would go back to the blank screen and lose what is typed.
const whenKnown = (query: { state: { data: unknown } }) => query.state.data !== undefined

export const meQuery = {
  queryKey: ['me'],
  queryFn: async () => (await api.GET('/me')).data!,
  refetchOnWindowFocus: whenKnown,
  refetchOnReconnect: whenKnown,
}

const Context = createContext<{ me: Profile; space: Space } | null>(null)

/** The signed-in person and the space shown: their first one, as there is no way to switch yet. */
export function useSession() {
  const session = useContext(Context)
  if (!session) throw new Error('useSession outside SessionGate')
  return session
}

/** Shows its children to a signed-in person only, and keeps them in place when the session ends. */
export function SessionGate({ children }: { children: ReactNode }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const query = useQuery(meQuery)
  const me = query.data
  const [expired, setExpired] = useState(false)
  const signedIn = !!me
  useEffect(() => (signedIn ? onSessionLost(() => setExpired(true)) : undefined), [signedIn])

  if (!me) {
    if (query.isPending) return <div className="splash" />
    const signedOut = query.error instanceof ApiError && query.error.code === 'unauthenticated'
    return <SignIn problem={signedOut ? undefined : query.error} onDone={() => query.refetch()} />
  }

  async function back() {
    const { data } = await api.GET('/me')
    // Someone else signed in: nothing of the other person may stay.
    if (data!.id !== me!.id) return location.assign('/')
    setExpired(false)
    await queries.invalidateQueries()
  }

  const space = me.spaces[0]
  return (
    <>
      {me.passkey_required ? (
        <AddPasskey codesLeft={me.recovery_codes_left} onDone={() => query.refetch()} />
      ) : !space ? (
        <AuthScreen title={t('noSpaceTitle')}>
          <Card>
            <p>{t('noSpaceText')}</p>
            <Button variant="primary" onPress={() => void signOut()}>
              {t('signOut')}
            </Button>
          </Card>
        </AuthScreen>
      ) : (
        <Context.Provider value={{ me, space }}>{children}</Context.Provider>
      )}
      {expired && (
        <Dialog title={t('expiredTitle')}>
          <p>{t('expiredText')}</p>
          <SignInButton onDone={back} />
          <Button variant="link" onPress={() => location.assign('/')}>
            {t('toSignIn')}
          </Button>
        </Dialog>
      )}
    </>
  )
}
