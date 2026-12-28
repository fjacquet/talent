// A day before the account begins is refused: who may change the account settles it with one press.
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../api/client'
import { useRefresh, type Account } from '../api/queries'
import { useSession } from '../auth/session'
import { dateText } from '../lib/dateInput'
import { parseBalanceInput } from '../lib/amountInput'
import { formatMoney } from '../money/money'
import { typed as written } from '../operations/fields'
import { Button } from '../ui/Button'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { useAction } from '../ui/useAction'
import { amountError } from './fields'
import { openingThatDay, type Moving } from './openingThatDay'

type Props = {
  account: Account
  /** The day chosen, ISO. */
  day: string
  /** What is about to be written on it. */
  entry: Moving
  /** Closes what would hide the settings. */
  onLeave?: () => void
}

/** Said under a date. */
export function BeforeOpening({ account, day, entry, onLeave }: Props) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const [moved, setMoved] = useState<string>()
  // As it was before the first press: a day moved back twice gives the entry back once.
  const [former, setFormer] = useState<{ opening: string; balance: string }>()
  const [own, setOwn] = useState<string>()
  const words = (iso: string) => dateText(iso, i18n.language, { day: 'numeric', month: 'long', year: 'numeric' })
  if (!day || !account.opening_date || day >= account.opening_date) {
    // Stays said, whatever becomes of the entry.
    return moved ? <p role="status">{t('openingMoved', { day: words(moved) })}</p> : null
  }
  const holder = account.level === 'holder'
  const was = former ?? { opening: account.opening_balance?.amount ?? '0', balance: account.balance?.amount ?? '0' }
  const money = (amount: string) => formatMoney({ amount, currency: account.currency }, i18n.language)
  const thatDay = openingThatDay(was.opening, account.currency, entry)
  const moves = thatDay !== null
  const text = own ?? (thatDay ? written(thatDay, i18n.language) : '')
  const read = parseBalanceInput(text, account.currency)
  const opening = !moves ? (former ? { amount: was.opening, currency: account.currency } : undefined) : 'error' in read ? undefined : read.amount
  return (
    <div role="alert">
      <p className="error">{t('addBeforeOpening', { day: words(account.opening_date) })}</p>
      {holder && (
        <>
          {moves && (
            <Field
              label={t('openingThatDay')}
              hint={own === undefined && thatDay !== undefined ? t('openingKeeps', { amount: money(was.balance) }) : thatDay === undefined && own === undefined ? t('openingAmountFirst') : undefined}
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
          <Button
            isDisabled={moves && !opening}
            isPending={busy}
            onPress={() =>
              void run(async () => {
                // The same figures sent again change nothing.
                const body = { opening_date: day, ...(opening && { opening_balance: opening }) }
                await api.PATCH('/spaces/{space}/accounts/{id}', { params: { path: { space: space.id, id: account.id } }, body })
                setFormer(was)
                setMoved(day)
                await refresh()
              })
            }
          >
            {t('openingMove', { day: words(day) })}
          </Button>
          {!moves && <p className="hint">{t('openingUnchanged', { amount: money(was.opening) })}</p>}
          <ErrorMessage error={error} />
          <Link to={`/accounts/${account.id}/edit`} onClick={onLeave}>
            {t('addAccountSettings')}
          </Link>
        </>
      )}
    </div>
  )
}
