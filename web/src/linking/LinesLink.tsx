import { useQuery } from '@tanstack/react-query'
import { Unlink2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { useSession } from '../auth/session'
import { bankLinesQuery } from './queries'

/** The way to the bank lines of an account that wait for someone; nothing when none does. */
export function LinesLink({ accountId }: { accountId: string }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const { data } = useQuery(bankLinesQuery(space.id, accountId))
  if (!data?.length) return null
  return (
    <Link to={`/accounts/${accountId}/lines`} className="button plain">
      <Unlink2 aria-hidden="true" />
      {t('linesLink', { count: data.length })}
    </Link>
  )
}
