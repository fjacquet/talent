import { Scale } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'

/** The way to check an account with its bank: from the account, and after an import. */
export function StatementLink({ accountId }: { accountId: string }) {
  const { t } = useTranslation()
  return (
    <Link to={`/accounts/${accountId}/statements`} className="button plain">
      <Scale aria-hidden="true" />
      {t('checkWithBank')}
    </Link>
  )
}
