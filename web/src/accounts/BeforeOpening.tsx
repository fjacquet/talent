// A securities movement dated before its account begins is refused. Who may change the account marks here
// that it will begin that day; the account is written when the movement is saved, and just before it.
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../api/client'
import type { Account } from '../api/queries'
import { useSession } from '../auth/session'
import { parseBalanceInput } from '../lib/amountInput'
import { dateText } from '../lib/dateInput'
import { D, formatMoney, round } from '../money/money'
import { typed as written } from '../operations/fields'
import { Button } from '../ui/Button'
import { Field } from '../ui/Field'
import { amountError } from './fields'
import { openingThatDay, type Moving } from './openingThatDay'

/**
 * Said under a date: `day` is the one chosen, ISO, and `entry` what is about to be written on it; onLeave
 * closes what would hide the settings. Save nothing while `blocked`, and call `write` first.
 */
export function useOpening(account: Account, day: string, entry: Moving, onLeave?: () => void) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const [chosen, setChosen] = useState(false)
  const [own, setOwn] = useState<string>()
  // As it was before the first write: saved again, the entry is given back once.
  const [former, setFormer] = useState<{ date: string; opening: string; balance: string; changed: boolean }>()

  const begins = former?.date ?? account.opening_date
  const early = !!day && !!begins && day < begins
  const holder = account.level === 'holder'
  const statements = useQuery({
    queryKey: ['statements', space.id, account.id],
    queryFn: async () => (await api.GET('/spaces/{space}/accounts/{id}/statements', { params: { path: { space: space.id, id: account.id } } })).data!,
    enabled: early && holder,
  })
  // A validated statement adds up from the opening balance: that one stays.
  const locked = !!statements.data?.statements.some((s) => s.state === 'done')

  const was = former ?? { date: account.opening_date ?? '', opening: account.opening_balance?.amount ?? '0', balance: account.balance?.amount ?? '0', changed: false }
  const money = (amount: string) => formatMoney({ amount, currency: account.currency }, i18n.language)
  const words = (iso: string) => dateText(iso, i18n.language, { day: 'numeric', month: 'long', year: 'numeric' })
  const thatDay = openingThatDay(was.opening, account.currency, entry)
  const moves = thatDay !== null
  const changes = moves && !locked
  const text = own ?? (thatDay ? written(thatDay, i18n.language) : '')
  const read = parseBalanceInput(text, account.currency)
  const figure = !changes ? { amount: was.opening, currency: account.currency } : 'error' in read ? undefined : read.amount
  // With the figure kept, the movement comes on top of today's balance.
  const later = locked && thatDay ? round(new D(was.balance).plus(was.opening).minus(thatDay), account.currency).amount : undefined

  const blocked = early && (!chosen || !figure || statements.isFetching)

  async function write() {
    if (!early || !chosen || !figure) return
    const changed = changes || was.changed
    // The same figures sent again change nothing.
    await api.PATCH('/spaces/{space}/accounts/{id}', {
      params: { path: { space: space.id, id: account.id } },
      body: { opening_date: day < (account.opening_date ?? day) ? day : account.opening_date!, ...(changed && { opening_balance: figure }) },
    })
    setFormer({ ...was, changed })
  }

  const node = early ? (
    <div role="alert">
      {!chosen ? (
        <p className="error">{t('addBeforeOpening', { day: words(account.opening_date!) })}</p>
      ) : (
        <p>{t(former ? 'openingMoved' : 'openingWill', { day: words(day), amount: figure ? money(figure.amount) : '…' })}</p>
      )}
      {holder && locked && moves && (
        <p className="hint">
          {t('openingLocked')} {later !== undefined && t('openingToday', { amount: money(later) })}
        </p>
      )}
      {holder && chosen && changes && (
        <Field
          label={t('openingThatDay')}
          hint={own !== undefined ? undefined : thatDay ? t('openingKeeps', { amount: money(was.balance) }) : t('openingAmountFirst')}
          value={text}
          onChange={setOwn}
          validate={(value) => {
            const parsed = parseBalanceInput(value, account.currency)
            return !value || !('error' in parsed) ? true : amountError(t, parsed.error, value, account.currency)
          }}
          // The iPhone keyboard of figures has no minus sign.
          inputProps={{ autoComplete: 'off', inputMode: text.startsWith('-') ? undefined : 'decimal' }}
        />
      )}
      {holder && chosen && !moves && <p className="hint">{t('openingUnchanged', { amount: money(was.opening) })}</p>}
      {holder && !chosen && <Button onPress={() => setChosen(true)}>{t('openingMove', { day: words(day) })}</Button>}
      {holder && chosen && !former && (
        <Button variant="link" onPress={() => (setChosen(false), setOwn(undefined))}>
          {t('openingBack')}
        </Button>
      )}
      {holder && !chosen && (
        <Link to={`/accounts/${account.id}/edit`} onClick={onLeave}>
          {t('addAccountSettings')}
        </Link>
      )}
    </div>
  ) : null

  return { node, blocked, write }
}
