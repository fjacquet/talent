// The pension accounts, shown apart from the total.
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import type { Account } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { NeedsNetwork } from '../offline/Offline'
import { Money } from '../ui/Money'
import { Missing } from './Balance'

/** One sum per currency of the pension accounts that are out of the total. */
export function PensionLine({ data }: { data: components['schemas']['Accounts'] }) {
  const { t } = useTranslation()
  if (!data.pension?.length) return null
  return (
    <div className="totals">
      <span>{t('pension')}</span>
      <span className="values">
        {data.pension.map((sum) => (
          <Money key={sum.currency} value={sum.amount} currency={sum.currency} />
        ))}
        <Missing unpriced={data.pension_unpriced} />
      </span>
    </div>
  )
}

/** What was paid this year into the 3a of who holds this account. */
export function Paid({ account }: { account: Account }) {
  return (
    <NeedsNetwork>
      <PaidThisYear account={account.id} />
    </NeedsNetwork>
  )
}

function PaidThisYear({ account }: { account: string }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const { data } = useQuery({
    queryKey: ['pension', space.id],
    queryFn: async () => (await api.GET('/spaces/{space}/pension', { params: { path: { space: space.id } } })).data!,
  })
  const found = data?.contributions.find((c) => c.accounts.includes(account))
  if (!data || !found) return null
  const { paid, ceiling, accounts } = found
  return (
    <div className="card">
      <p>
        {t('pensionPaid', { year: data.year })} <Money value={paid.amount} currency={paid.currency} />
        {ceiling && (
          <>
            {' '}
            {t('pensionPaidOf')} <Money value={ceiling.amount} currency={ceiling.currency} />
          </>
        )}
      </p>
      {ceiling && <p className="hint">{t('pensionCeiling')}</p>}
      {accounts.length > 1 && <p className="hint">{t('pensionPaidOn', { count: accounts.length })}</p>}
    </div>
  )
}
