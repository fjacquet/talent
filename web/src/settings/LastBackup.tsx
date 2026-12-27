import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { meQuery } from '../auth/session'
import { useOffline } from '../offline/Offline'
import { backupAge } from './backupAge'

/** When the server last sent a backup away. Without network nothing: the device only knows an old answer. */
export function LastBackup({ lateOnly }: { lateOnly?: boolean }) {
  const { t, i18n } = useTranslation()
  // Asked again by each screen that shows it, and counted as of that answer: an old one never looks late.
  const { data, dataUpdatedAt } = useQuery(meQuery)
  const offline = useOffline()
  const age = backupAge(data?.last_backup_at, dataUpdatedAt, i18n.language)
  if (offline || !age || (lateOnly && !age.late)) return null
  return <p className={age.late ? 'error' : 'hint'}>{t(age.late ? 'backupLate' : 'backupLast', { ago: age.ago })}</p>
}
