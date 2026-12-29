// What the screens show and do about the network: the copy, the entries that wait, and their limits.
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { FileUp } from 'lucide-react'
import { useEffect, useState, useSyncExternalStore } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api, ApiError, connection, onWritten, seenByServer } from '../api/client'
import { accountsQuery, categoriesQuery, type Account } from '../api/queries'
import { useSession } from '../auth/session'
import { signOut } from '../auth/signOut'
import { regional } from '../i18n'
import { today } from '../lib/dateInput'
import { add, parseMoney } from '../money/money'
import { Balance } from '../accounts/Balance'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Confirm } from '../ui/Confirm'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { errorText } from '../ui/errorText'
import { Money } from '../ui/Money'
import { useAction } from '../ui/useAction'
import { useToast } from '../ui/Toast'
import { writtenDate } from '../operations/fields'
import { copyOf, expire, forget, onCopy, renew } from './copy'
import { canKeep, installed } from './db'
import { discard, erase, flush, onQueue, queued, retryStuck, sending, stuck, type Queued } from './queue'

export const useOffline = () => useSyncExternalStore(connection.subscribe, connection.down)

/** Sends what waits and renews the copy: on opening, on coming back, when the network returns, and after a saving. */
export function Sync() {
  const { me, space } = useSession()
  const queries = useQueryClient()
  useEffect(() => {
    const contact = async (now = false) => {
      await flush(me.id)
      void renew(me, space.id, now)
    }
    void contact(true)
    // So that the system does not take the entries back. The answer is shown in the settings.
    if (installed()) void navigator.storage?.persist?.().catch(() => {})
    const back = () => {
      if (document.visibilityState !== 'visible') return
      // An installed app is resumed, not opened again.
      retryStuck()
      void expire().then(() => contact())
    }
    const online = () => void contact().then(() => queries.invalidateQueries())
    const offline = () => connection.set(true)
    // A server in trouble says nothing when it is better: asked again while something waits.
    const retry = setInterval(() => {
      void queued().then(async (list) => {
        if (list.some((e) => e.user === me.id && !e.sent && !e.refused && !stuck(e))) await contact()
      })
    }, 60_000)
    const stops = [
      onQueue('changed', () => void queries.invalidateQueries({ queryKey: ['queue'] })),
      onQueue('sent', () => void queries.invalidateQueries()),
      // Every writing of this device goes into its copy.
      onWritten(() => void renew(me, space.id, true)),
      onCopy((gone) => void queries.invalidateQueries({ queryKey: [gone ? 'me' : 'kept'] })),
    ]
    document.addEventListener('visibilitychange', back)
    addEventListener('online', online)
    addEventListener('offline', offline)
    return () => {
      clearInterval(retry)
      stops.forEach((stop) => stop())
      document.removeEventListener('visibilitychange', back)
      removeEventListener('online', online)
      removeEventListener('offline', offline)
    }
  }, [me.id, space.id])
  // One lost answer says « no network » and switches screens off: asked again until the server is there.
  const offline = useOffline()
  useEffect(() => {
    if (!offline) return
    const ask = setInterval(() => {
      void api
        .GET('/me')
        .catch(() => {})
        // What failed meanwhile is asked for again. The installed app may have answered from its copy.
        .then(() => (connection.down() ? undefined : queries.invalidateQueries()))
    }, 5_000)
    return () => clearInterval(ask)
  }, [offline])
  return null
}

const useQueue = () =>
  useQuery({ queryKey: ['queue'], queryFn: async () => ({ list: await queued(), sending: await sending() }), gcTime: 0 }).data ?? {
    list: [] as Queued[],
    sending: new Set<string>(),
  }

/** The copy of the shown family, read when something needs it. */
export function useCopy(enabled: boolean) {
  const { me, space } = useSession()
  return useQuery({ queryKey: ['kept', me.id, space.id], queryFn: async () => (await copyOf(me.id, space.id)) ?? null, enabled }).data
}

/**
 * The entries of this person that neither the copy nor an answer of the server shows, in the shown
 * family or in one that they have left.
 */
function useWaiting() {
  const { me, space } = useSession()
  const mine = useQueue().list.filter((e) => e.user === me.id && (e.space === space.id || !me.spaces.some((s) => s.id === e.space)))
  const copy = useCopy(mine.length > 0)
  const books = new Set(copy?.data.operations.map((o) => o.id))
  return mine.filter((e) => !!e.refused || !(seenByServer(e.id) || books.has(e.id)))
}

/** Without network, figures over days that the copy does not all hold say from which day they are whole. */
export function CompleteFrom({ from, className = 'hint' }: { from: string; className?: string }) {
  const { t } = useTranslation()
  const offline = useOffline()
  const copy = useCopy(offline)
  if (!offline || !copy || from >= copy.data.from) return null
  return <p className={className}>{t('completeFrom', { date: writtenDate(copy.data.from) })}</p>
}

/** Over the bottom of the screen, so that nothing moves when it comes and goes. */
export function Network() {
  const { t, i18n } = useTranslation()
  const offline = useOffline()
  const copy = useCopy(offline)
  const count = useWaiting().filter((e) => !e.sent && !e.refused).length
  const at = copy && new Date(copy.at)
  const format = (options: Intl.DateTimeFormatOptions) => new Intl.DateTimeFormat(regional(i18n.language), options).format(at!)
  return (
    <div className="network">
      {/* Only the state is announced: the count changes with each entry. */}
      <p role="status">
        {offline &&
          (at
            ? t('offlineCopy', { date: format({ day: 'numeric', month: 'long' }), time: format({ hour: '2-digit', minute: '2-digit' }) })
            : t('offlineTitle'))}
      </p>
      {count > 0 && <p>{t('waitingCount', { count })}</p>}
    </div>
  )
}

/** The entries of this person that are not yet in the books shown, and whether others wait here. */
export function Waiting({ account }: { account?: string }) {
  const { t } = useTranslation()
  const { me, space } = useSession()
  const accounts = useQuery(accountsQuery(space.id))
  const categories = useQuery(categoriesQuery(space.id))
  const keeping = useQuery({ queryKey: ['canKeep'], queryFn: canKeep })
  const [erasing, setErasing] = useState<Queued>()
  const queue = useQueue()
  const toast = useToast()
  const others = queue.list.some((e) => e.user !== me.id && !e.sent)
  const list = useWaiting().filter((e) => !account || e.input.account_id === account)
  const name = (e: Queued) =>
    e.input.payee || categories.data?.find((c) => c.id === e.input.splits?.[0]?.category_id)?.name || t('noCategory')
  return (
    <>
      {installed() && keeping.data === false && !account && <p className="hint">{t('nothingKept')}</p>}
      {others && !account && <p className="hint">{t('othersWaiting')}</p>}
      {list.length > 0 && (
        <section className="waiting">
          <h2>{t('toSendTitle')}</h2>
          <ul className="card list">
            {list.map((e) => (
              <li key={e.id}>
                <span className="who">{name(e)}</span>
                <Money value={e.input.amount.amount} currency={e.input.amount.currency} signed />
                <span className="sub">
                  {[
                    e.input.operated_on && writtenDate(e.input.operated_on),
                    accounts.data?.accounts.find((a) => a.id === e.input.account_id)?.name ?? t('accountNotAccessible'),
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                </span>
                <span className={e.refused ? 'state error' : 'state'}>
                  {e.refused
                    ? t('refused', { reason: t(`refused_${e.refused}`, { defaultValue: errorText(t, new ApiError(422, e.refused)) }) })
                    : t(queue.sending.has(e.id) ? 'sending' : e.sent ? 'sentNotInCopy' : stuck(e) ? 'stuckEntry' : 'toSend')}
                </span>
                {!e.sent && !queue.sending.has(e.id) && (
                  <span className="actions">
                    <Link to={`/operations/new?queued=${e.id}`} className="button plain" aria-label={t('correctEntry', { name: name(e) })}>
                      {t('edit')}
                    </Link>
                    <Button variant="link" className="danger" aria-label={t('eraseEntry', { name: name(e) })} onPress={() => setErasing(e)}>
                      {t('erase')}
                    </Button>
                  </span>
                )}
              </li>
            ))}
          </ul>
        </section>
      )}
      {erasing && (
        <Confirm
          title={t('eraseTitle')}
          confirm={t('erase')}
          keep={t('keep')}
          onClose={() => setErasing(undefined)}
          onConfirm={async () => {
            // Left meanwhile, or open in another window.
            if (!(await erase(erasing.id))) toast({ message: t('sending') })
            setErasing(undefined)
          }}
        >
          <p>{t('eraseText')}</p>
        </Confirm>
      )}
    </>
  )
}

/**
 * What was entered on this device for a family that one is no longer in, a deleted one, and never sent:
 * said on the screens that stand where its books were.
 */
export function Unsent({ me }: { me: { id: string; spaces: { id: string }[] } }) {
  const { t } = useTranslation()
  const list = useQueue().list.filter((e) => e.user === me.id && !e.sent && !me.spaces.some((s) => s.id === e.space))
  if (!list.length) return null
  return (
    <section className="waiting">
      <h2>{t('unsentTitle')}</h2>
      <ul className="card list">
        {list.map((e) => (
          <li key={e.id}>
            <span className="who">{e.input.payee || t('noCategory')}</span>
            <Money value={e.input.amount.amount} currency={e.input.amount.currency} signed />
            <span className="sub">{e.input.operated_on && writtenDate(e.input.operated_on)}</span>
          </li>
        ))}
      </ul>
    </section>
  )
}

/** The account is gone: nothing of it stays on this device. */
export async function forgetPerson(user: string) {
  await forget()
  for (const e of await queued()) if (e.user === user) await discard(e.id)
}

/** The balance with what waits on this device, beside that of the server. */
export function Estimate({ account }: { account: Account }) {
  const { t } = useTranslation()
  const pending = useWaiting().filter(
    (e) => !e.refused && e.input.account_id === account.id && (e.input.operated_on ?? '') <= today(),
  )
  if (!pending.length || !account.balance) return null
  const total = pending.reduce((sum, e) => add(sum, parseMoney(e.input.amount.amount, account.currency)), account.balance)
  return (
    <span className="estimated">
      {t('estimated')} <Balance currency={account.currency} amount={total.amount} />
    </span>
  )
}

/** A way to what needs the server: without it, a disabled button and the reason. */
export function NetworkLink({ to, className = 'button plain', children }: { to: string; className?: string; children: React.ReactNode }) {
  const { t } = useTranslation()
  if (!useOffline()) {
    return (
      <Link to={to} className={className}>
        {children}
      </Link>
    )
  }
  return (
    <>
      <Button isDisabled className={className.replace(/\bbutton\b|\b(plain|primary)\b/g, '').trim()}>
        {children}
      </Button>
      <p className="hint">{t('needsNetwork')}</p>
    </>
  )
}

export function ImportLink({ className }: { className?: string }) {
  const { t } = useTranslation()
  return (
    <NetworkLink to="/import" className={className}>
      <FileUp aria-hidden="true" />
      {t('import')}
    </NetworkLink>
  )
}

/** A screen, or a part, where every button and field needs the server. */
export function NeedsNetwork({ children }: { children: React.ReactNode }) {
  const { t } = useTranslation()
  const offline = useOffline()
  // Always there: what is typed survives the network going and coming.
  return (
    <fieldset className="needs-network" disabled={offline}>
      {offline && <p className="hint">{t('needsNetwork')}</p>}
      {children}
    </fieldset>
  )
}

/** Signing out erases the copy. What still waits is said first: send it, keep it or erase it. */
export function SignOutButton({ children }: { children: React.ReactNode }) {
  const { t } = useTranslation()
  const { me } = useSession()
  const { busy, error, run } = useAction()
  const offline = useOffline()
  const [count, setCount] = useState(0)
  const mine = async () => (await queued()).filter((e) => e.user === me.id && !e.sent)
  return (
    <>
      <ErrorMessage error={error} />
      <Button
        isPending={busy}
        onPress={() =>
          run(async () => {
            const waiting = (await mine()).length
            if (waiting) setCount(waiting)
            else await signOut()
          })
        }
      >
        {children}
      </Button>
      {count > 0 && (
        <Dialog title={t('signOutWaitingTitle', { count })} onClose={() => setCount(0)}>
          <p>{t('signOutWaitingText')}</p>
          {offline && <p className="hint">{t('needsNetwork')}</p>}
          <ErrorMessage error={error} />
          <Button
            variant="primary"
            isPending={busy}
            onPress={() =>
              run(async () => {
                await flush(me.id)
                const left = (await mine()).length
                if (!left) await signOut()
                else setCount(left)
              })
            }
          >
            {t('sendThenSignOut')}
          </Button>
          <Button onPress={() => run(signOut)}>{t('keepThenSignOut')}</Button>
          <Button
            variant="link"
            className="danger"
            onPress={() =>
              run(() =>
                signOut(async () => {
                  // Open in a form elsewhere too: the person asked. One on its way reaches the books.
                  const away = await sending()
                  for (const e of await mine()) if (!away.has(e.id)) await discard(e.id)
                }),
              )
            }
          >
            {t('eraseThenSignOut')}
          </Button>
          <Button variant="link" onPress={() => setCount(0)}>
            {t('cancel')}
          </Button>
        </Dialog>
      )}
    </>
  )
}

/** What this device keeps, and whether the system may take it back. */
export function DeviceStorage() {
  const { t } = useTranslation()
  const state = useQuery({
    queryKey: ['storage'],
    queryFn: async () => {
      if (!(await canKeep())) return 'nothingKept'
      return (await navigator.storage?.persisted?.()) ? 'storageDurable' : 'storageNotDurable'
    },
  })
  if (!installed()) {
    return (
      <Card>
        <p>{t('notInstalled')}</p>
      </Card>
    )
  }
  return (
    <Card>
      <p>{t('offlineAbout')}</p>
      {state.data && <p className="hint">{t(state.data)}</p>}
    </Card>
  )
}
