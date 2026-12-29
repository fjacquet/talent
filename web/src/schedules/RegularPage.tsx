// The payments that come back in the history and are in no schedule, each to repeat or to set aside.
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import { useBooks, useRefresh } from '../api/queries'
import { useSession } from '../auth/session'
import { useOffline } from '../offline/Offline'
import { canEdit } from '../operations/actions'
import { writtenDate } from '../operations/fields'
import type { components } from '../api/schema'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { useRegulars } from './queries'
import { RepeatDialog } from './RepeatDialog'

type Regular = components['schemas']['Regular']

export function RegularPage() {
  const { t } = useTranslation()
  const { space } = useSession()
  const { books, queries } = useBooks(space.id)
  const offline = useOffline()
  const refresh = useRefresh()
  const toast = useToast()
  const { busy, error, run } = useAction()
  const [repeating, setRepeating] = useState<Regular>()
  const book = useRegulars(space.id)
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

  if (!books || !book.data) {
    return (
      <Page title={t('regulars')}>
        <Pending queries={[book, ...queries]} />
      </Page>
    )
  }
  const { accounts } = books
  const { regulars, yearly } = book.data
  const head = yearly.length > 0 && (
    <p>
      {t('regularsYearly')}{' '}
      {yearly.map((m, i) => (
        <span key={m.currency}>
          {i > 0 && ' · '}
          <Money value={m.amount} currency={m.currency} emphasis />
        </span>
      ))}
    </p>
  )
  return (
    <Page title={t('regulars')} head={head}>
      {regulars.length === 0 && <p className="hint">{t('noRegulars')}</p>}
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
    </Page>
  )
}
