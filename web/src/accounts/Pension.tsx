// The pension accounts, shown apart from the total.
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import type { Account } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { D } from '../money/money'
import { NeedsNetwork } from '../offline/Offline'
import { Money } from '../ui/Money'
import { Missing } from './Balance'

/** One sum per currency of the pension accounts that are out of the total. */
export function PensionLine({ data }: { data: components['schemas']['Accounts'] }) {
  const { t } = useTranslation()
  // No line for what is worth nothing; what lacks a price is still said.
  const sums = data.pension?.filter((sum) => !new D(sum.amount).isZero()) ?? []
  if (!sums.length && !data.pension_unpriced?.length) return null
  return (
    <div className="totals">
      <span>{t('pension')}</span>
      <span className="values">
        {sums.map((sum) => (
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

/** What was paid this year into each 3a that one reads. */
export function usePension() {
  const { space } = useSession()
  return useQuery({
    queryKey: ['pension', space.id],
    queryFn: async () => (await api.GET('/spaces/{space}/pension', { params: { path: { space: space.id } } })).data!,
  })
}

function PaidThisYear({ account }: { account: string }) {
  const { data } = usePension()
  const found = data?.contributions.find((c) => c.accounts.includes(account))
  if (!data || !found) return null
  return (
    <div className="card">
      <PaidFigures year={data.year} found={found} />
    </div>
  )
}

/** What one person paid in a year, beside the ceiling. */
export function PaidFigures({ year, found }: { year: number; found: NonNullable<ReturnType<typeof usePension>['data']>['contributions'][number] }) {
  const { t } = useTranslation()
  const { paid, ceiling, accounts } = found
  return (
    <>
      <p>
        {t('pensionPaid', { year })} <Money value={paid.amount} currency={paid.currency} />
        {ceiling && (
          <>
            {' '}
            {t('pensionPaidOf')} <Money value={ceiling.amount} currency={ceiling.currency} />
          </>
        )}
      </p>
      {ceiling && <p className="hint">{t('pensionCeiling')}</p>}
      {accounts.length > 1 && <p className="hint">{t('pensionPaidOn', { count: accounts.length })}</p>}
    </>
  )
}
