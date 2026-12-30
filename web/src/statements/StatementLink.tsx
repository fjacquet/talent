import { Scale } from 'lucide-react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import type { Account } from '../api/queries'
import { useSession } from '../auth/session'
import { NetworkLink } from '../offline/Offline'
import { checkable } from './checkable'

/** The way to check an account with its bank: from the account, and after an import. */
export function StatementLink({ accountId }: { accountId: string }) {
  const { t } = useTranslation()
  return (
    <NetworkLink to={`/accounts/${accountId}/statements`}>
      <Scale aria-hidden="true" />
      {t('checkWithBank')}
    </NetworkLink>
  )
}

/** On the page of an account. One of securities keeps the way only while it has a statement, to undo it. */
export function AccountStatementLink({ account }: { account: Account }) {
  const { space } = useSession()
  const statements = useQuery({
    queryKey: ['statements', space.id, account.id],
    enabled: !checkable(account),
    queryFn: async () => (await api.GET('/spaces/{space}/accounts/{id}/statements', { params: { path: { space: space.id, id: account.id } } })).data!,
  })
  return (checkable(account) || !!statements.data?.statements.length) && <StatementLink accountId={account.id} />
}
