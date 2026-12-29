import { useQuery, useQueryClient } from '@tanstack/react-query'
import { createContext, useContext, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Navigate, useLocation } from 'react-router'
import { api, ApiError, onSessionLost, onSpaceDeleted } from '../api/client'
import type { components } from '../api/schema'
import { Deleted, told } from '../family/Deleted'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { useAction } from '../ui/useAction'
import { useReauth } from './reauth'
import { Confirm } from '../ui/Confirm'
import { AddPasskey } from './AddPasskey'
import { AuthScreen } from './AuthScreen'
import { keepOnly, renew } from '../offline/copy'
import { forgetPerson, Sync, Unsent } from '../offline/Offline'
import { SignIn, SignInButton } from './SignIn'
import { endSignOut, signOut } from './signOut'
import { onSignInElsewhere } from './tabs'
import { chooseColor } from '../theme'

export type Profile = components['schemas']['Profile']
export type Space = components['schemas']['Space']

// Without a profile, a new request would go back to the blank screen and lose what is typed.
const whenKnown = (query: { state: { data: unknown } }) => query.state.data !== undefined

export const meQuery = {
  queryKey: ['me'],
  queryFn: async () => {
    // A sign-out that the server has not heard of yet comes first.
    await endSignOut()
    return (await api.GET('/me')).data!
  },
  refetchOnWindowFocus: whenKnown,
  refetchOnReconnect: whenKnown,
}

const Context = createContext<{ me: Profile; space: Space } | null>(null)

// The family shown, kept per device.
const chosenKey = 'talent.space'

function chosen(): string | null {
  try {
    return localStorage.getItem(chosenKey)
  } catch {
    return null
  }
}

/** Shows another family on a new page, so that nothing of this one stays on screen or in memory. */
export function chooseSpace(id: string) {
  try {
    localStorage.setItem(chosenKey, id)
  } catch {
    // shortcut: with storage blocked the choice is lost and the first family shows.
  }
  location.assign('/')
}

/** Only who administers a family may make another. */
export const administers = (me: Profile) => me.spaces.some((s) => s.role === 'admin')

/** The signed-in person and the space shown. */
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
  const { refetch } = query
  // The new profile no longer has the family: another page, which says what happened.
  useEffect(() => (signedIn ? onSpaceDeleted(() => void refetch()) : undefined), [signedIn, refetch])
  const [, setContinued] = useState(0)
  useEffect(() => (signedIn ? onSignInElsewhere(() => void refetch()) : undefined), [signedIn, refetch])
  // Whoever this page was opened for. Another person gets another page, with nothing of this one.
  const first = useRef<string>(undefined)
  first.current ??= me?.id
  // The family this page shows. When the person is no longer in it, another page, for the same reason.
  const shown = useRef<string>(undefined)
  const space = me?.spaces.find((s) => s.id === (shown.current ?? chosen())) ?? me?.spaces[0]
  const gone = !!me && !!shown.current && space?.id !== shown.current
  if (!gone) shown.current ??= space?.id
  const other = !!me && (me.id !== first.current || gone)
  useEffect(() => {
    if (other) location.assign('/')
  }, [other])

  useEffect(() => {
    if (me && !other) void keepOnly(me)
  }, [me, other])

  // The colour of who is signed in, and the usual one before the sign-in screen. A profile kept by an earlier
  // version has none.
  const out = query.error instanceof ApiError && query.error.code === 'unauthenticated'
  useEffect(() => {
    if (me) chooseColor(me.color ?? 'green')
    else if (out) chooseColor('green')
  }, [me, out])

  if (other) return <div className="splash" />
  if (!me) {
    if (query.isPending) return <div className="splash" />
    if (!out) return <Unreachable error={query.error} retry={() => void refetch()} />
    return <SignIn onDone={() => refetch()} />
  }

  // Said once to who has another family to go to, and for as long as there is none to who has not.
  // A profile that the device kept from an earlier version has no list.
  const all = me.deleted_spaces ?? []
  const gones = me.spaces.length ? all.filter((family) => !told(family)) : all

  async function back() {
    const { data } = await api.GET('/me')
    // Someone else signed in: nothing of the other person may stay.
    if (data!.id !== me!.id) return location.assign('/')
    setExpired(false)
    // The end of the session erased it, and nothing else asks for another before the next return.
    if (space) void renew(data!, space.id, true)
    await queries.invalidateQueries()
  }

  return (
    <>
      {me.passkey_required ? (
        <AddPasskey codesLeft={me.recovery_codes_left} onDone={() => query.refetch()} />
      ) : gones.length > 0 ? (
        <Deleted me={me} families={gones} onContinue={space && (() => setContinued((n) => n + 1))} />
      ) : !space ? (
        <NoSpace me={me} />
      ) : (
        <Context.Provider value={{ me, space }}>
          <Sync />
          <OwnHistory who={`${me.id} ${space.id}`}>{children}</OwnHistory>
        </Context.Provider>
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

/**
 * The browser keeps each screen of this window in its history, with what its address and its state hold.
 * A screen of another person, or of another family, is not shown again.
 */
function OwnHistory({ who, children }: { who: string; children: ReactNode }) {
  const location = useLocation()
  const stamp = (history.state as { who?: string } | null)?.who
  useLayoutEffect(() => {
    if (!stamp) history.replaceState({ ...history.state, who }, '')
  }, [location, who, stamp])
  return stamp && stamp !== who ? <Navigate to="/" replace /> : children
}

/** Nothing says who this is: the server was not reached, or answered badly. */
function Unreachable({ error, retry }: { error: unknown; retry: () => void }) {
  const { t } = useTranslation()
  useEffect(() => {
    addEventListener('online', retry)
    return () => removeEventListener('online', retry)
  }, [retry])
  return (
    <AuthScreen title={t('title')}>
      <Card>
        {error instanceof ApiError && error.code === 'offline' && <h2>{t('offlineTitle')}</h2>}
        <ErrorMessage error={error} />
        <Button variant="primary" onPress={retry}>
          {t('retry')}
        </Button>
      </Card>
    </AuthScreen>
  )
}

function NoSpace({ me }: { me: Profile }) {
  const { t } = useTranslation()
  const { busy, error, run } = useAction()
  const reauth = useReauth()
  const [asking, setAsking] = useState(false)
  return (
    <AuthScreen title={t('noSpaceTitle')}>
      <Unsent me={me} />
      <Card>
        <p>{t('noSpaceText')}</p>
        <ErrorMessage error={error} />
        <Button variant="primary" isPending={busy} onPress={() => run(signOut)}>
          {t('signOut')}
        </Button>
        <Button variant="link" className="danger" onPress={() => setAsking(true)}>
          {t('deleteMe')}
        </Button>
      </Card>
      {asking && (
        <Confirm
          title={t('deleteMeTitle')}
          confirm={t('deleteMe')}
          onClose={() => setAsking(false)}
          onConfirm={async () => {
            await reauth(() => api.DELETE('/me'))
            await forgetPerson(me.id)
            location.assign('/')
          }}
        >
          <p>{t('deleteMeText')}</p>
        </Confirm>
      )}
    </AuthScreen>
  )
}
