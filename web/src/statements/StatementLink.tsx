import { Scale } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { NetworkLink } from '../offline/Offline'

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
