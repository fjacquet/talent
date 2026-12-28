// The payments that come back in the history and are in no schedule, each to repeat or to set aside.
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import { useRefresh, type Account } from '../api/queries'
import { useSession } from '../auth/session'
import { canEdit } from '../operations/actions'
import { writtenDate } from '../operations/fields'
import type { components } from '../api/schema'
import { Button } from '../ui/Button'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { RepeatDialog } from './RepeatDialog'

type Regular = components['schemas']['Regular']

export function Regulars({ accounts, offline }: { accounts: Map<string, Account>; offline: boolean }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const toast = useToast()
  const { busy, error, run } = useAction()
  const [repeating, setRepeating] = useState<Regular>()
  const book = useQuery({
    queryKey: ['regulars', space.id],
    queryFn: async () => (await api.GET('/spaces/{space}/regulars', { params: { path: { space: space.id } } })).data!,
  })
  const pair = (r: Regular) => ({ params: { path: { space: space.id, account: r.account_id, payee: r.payee_id } } })
  const path = '/spaces/{space}/regulars/ignored/{account}/{payee}'

  async function ignore(r: Regular) {
    await api.PUT(path, pair(r))
    const undo = () =>
      void run(async () => {
        await api.DELETE(path, pair(r))
        await refresh()
      })
    toast({ message: t('regularIgnored'), action: { label: t('undo'), run: undo } })
    await refresh()
  }

  if (offline && !book.data) return null
  if (!book.data) return <Pending queries={[book]} />
  const { regulars, yearly } = book.data
  if (regulars.length === 0 && yearly.length === 0) return null
  return (
    <>
      <h2>{t('regulars')}</h2>
      {yearly.length > 0 && (
        <p>
          {t('regularsYearly')}{' '}
          {yearly.map((m, i) => (
            <span key={m.currency}>
              {i > 0 && ' · '}
              <Money value={m.amount} currency={m.currency} />
            </span>
          ))}
        </p>
      )}
      {regulars.length > 0 && (
        <ul className="card list lines" aria-label={t('regulars')}>
          {regulars.map((r) => (
            <li key={r.operation_id}>
              <span>
                {r.name}
                <small className="hint">
                  {[t('rhythm_month', { count: r.every_months }), accounts.get(r.account_id)?.name].filter(Boolean).join(' · ')}
                </small>
                <small className="hint">
                  <Money value={r.yearly.amount} currency={r.yearly.currency} /> {t('regularPerYear')}
                </small>
                {r.missing && <small className="error">{t('regularMissing', { date: writtenDate(r.last_on) })}</small>}
                {canEdit(accounts.get(r.account_id)) && (
                  <Button isDisabled={offline} aria-label={t('regularRepeatNamed', { name: r.name })} onPress={() => setRepeating(r)}>
                    {t('repeat')}
                  </Button>
                )}
                <Button
                  variant="link"
                  isDisabled={busy || offline}
                  aria-label={t('regularIgnoreNamed', { name: r.name })}
                  onPress={() => void run(() => ignore(r))}
                >
                  {t('regularIgnore')}
                </Button>
              </span>
              <span>
                <Money value={r.last.amount} currency={r.last.currency} />
                {r.before && (
                  <small className="hint">
                    {t('regularBefore')} <Money value={r.before.amount} currency={r.before.currency} />
                  </small>
                )}
              </span>
            </li>
          ))}
        </ul>
      )}
      <ErrorMessage error={error} />
      {repeating && (
        <RepeatDialog
          operation={{ id: repeating.operation_id, amount: repeating.last }}
          rhythm={repeating.every_months === 12 ? { every: '1', unit: 'year' } : { every: String(repeating.every_months), unit: 'month' }}
          onClose={() => setRepeating(undefined)}
        />
      )}
    </>
  )
}
