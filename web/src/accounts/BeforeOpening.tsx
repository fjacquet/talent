// A day before the account begins is refused: who may change the account settles it with one press.
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../api/client'
import { useRefresh, type Account } from '../api/queries'
import { useSession } from '../auth/session'
import { dateText } from '../lib/dateInput'
import { formatMoney } from '../money/money'
import { Button } from '../ui/Button'
import { ErrorMessage } from '../ui/ErrorMessage'
import { useAction } from '../ui/useAction'

/** Said under a date: day is the one chosen, ISO; onLeave closes what would hide the settings. */
export function BeforeOpening({ account, day, onLeave }: { account: Account; day: string; onLeave?: () => void }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const [moved, setMoved] = useState<string>()
  const words = (iso: string) => dateText(iso, i18n.language, { day: 'numeric', month: 'long', year: 'numeric' })
  if (!day || !account.opening_date || day >= account.opening_date) {
    // Stays said, whatever becomes of the entry.
    return moved ? <p role="status">{t('openingMoved', { day: words(moved) })}</p> : null
  }
  const holder = account.level === 'holder'
  return (
    <div role="alert">
      <p className="error">{t('addBeforeOpening', { day: words(account.opening_date) })}</p>
      {holder && (
        <>
          <Button
            isPending={busy}
            onPress={() =>
              void run(async () => {
                // The same day sent again changes nothing.
                await api.PATCH('/spaces/{space}/accounts/{id}', { params: { path: { space: space.id, id: account.id } }, body: { opening_date: day } })
                setMoved(day)
                await refresh()
              })
            }
          >
            {t('openingMove', { day: words(day) })}
          </Button>
          <p className="hint">{t('openingUnchanged', { amount: formatMoney({ amount: account.opening_balance?.amount ?? '0', currency: account.currency }, i18n.language) })}</p>
          <ErrorMessage error={error} />
          <Link to={`/accounts/${account.id}/edit`} onClick={onLeave}>
            {t('addAccountSettings')}
          </Link>
        </>
      )}
    </div>
  )
}
