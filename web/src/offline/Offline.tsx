// What the screens show and do about the network: the copy, the entries that wait, and their limits.
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { FileUp } from 'lucide-react'
import { useEffect, useState, useSyncExternalStore } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { ApiError, connection } from '../api/client'
import { accountsQuery, categoriesQuery, type Account } from '../api/queries'
import { useSession } from '../auth/session'
import { signOut } from '../auth/signOut'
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
import { writtenDate } from '../operations/fields'
import { copyOf, renew } from './copy'
import { canKeep } from './db'
import { erase, flush, onQueue, queued, type Queued } from './queue'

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
    void navigator.storage?.persist?.().catch(() => {})
    const back = () => {
      if (document.visibilityState === 'visible') void contact()
    }
    const online = () => void contact().then(() => queries.invalidateQueries())
    const offline = () => connection.set(true)
    // A server in trouble says nothing when it is better: asked again while something waits.
    const retry = setInterval(() => {
      void queued().then(async (list) => {
        if (list.some((e) => e.user === me.id && !e.sent && !e.refused)) await contact()
      })
    }, 60_000)
    const stops = [
      onQueue('changed', () => void queries.invalidateQueries({ queryKey: ['queue'] })),
      onQueue('sent', () => void renew(me, space.id, true).then(() => queries.invalidateQueries())),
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
  return null
}

const useQueue = () => useQuery({ queryKey: ['queue'], queryFn: queued, gcTime: 0 }).data ?? []

/** What `user` has in this space that the server, or else the copy, does not show yet. */
function useWaiting() {
  const { me, space } = useSession()
  const offline = useOffline()
  return useQueue().filter((e) => e.user === me.id && e.space === space.id && (!e.sent || offline))
}

/** Over the bottom of the screen, so that nothing moves when it comes and goes. */
export function Network() {
  const { t, i18n } = useTranslation()
  const { me, space } = useSession()
  const offline = useOffline()
  const copy = useQuery({ queryKey: ['kept', me.id, space.id], queryFn: async () => (await copyOf(me.id, space.id)) ?? null, enabled: offline })
  const count = useWaiting().filter((e) => !e.sent && !e.refused).length
  const at = copy.data && new Date(copy.data.at)
  const format = (options: Intl.DateTimeFormatOptions) => new Intl.DateTimeFormat(i18n.language === 'fr' ? 'fr-CH' : 'en-GB', options).format(at!)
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
  const others = useQueue().some((e) => e.user !== me.id && !e.sent)
  const list = useWaiting().filter((e) => !account || e.input.account_id === account)
  const name = (e: Queued) =>
    e.input.payee || categories.data?.find((c) => c.id === e.input.splits?.[0]?.category_id)?.name || t('noCategory')
  return (
    <>
      {keeping.data === false && !account && <p className="hint">{t('nothingKept')}</p>}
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
                    : t(e.sent ? 'sentNotInCopy' : 'toSend')}
                </span>
                {!e.sent && (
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
            await erase(erasing.id)
            setErasing(undefined)
          }}
        >
          <p>{t('eraseText')}</p>
        </Confirm>
      )}
    </>
  )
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

/** Reading a file needs the server. */
export function ImportLink({ className = 'button plain' }: { className?: string }) {
  const { t } = useTranslation()
  const offline = useOffline()
  const content = (
    <>
      <FileUp aria-hidden="true" />
      {t('import')}
    </>
  )
  if (!offline) {
    return (
      <Link to="/import" className={className}>
        {content}
      </Link>
    )
  }
  return (
    <>
      <Button isDisabled className={className.replace(/\bbutton\b|\bplain\b/g, '').trim()}>
        {content}
      </Button>
      <p className="hint">{t('needsNetwork')}</p>
    </>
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
              run(async () => {
                for (const e of await mine()) await erase(e.id)
                await signOut()
              })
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
  return (
    <Card>
      <p>{t('offlineAbout')}</p>
      {state.data && <p className="hint">{t(state.data)}</p>}
    </Card>
  )
}
