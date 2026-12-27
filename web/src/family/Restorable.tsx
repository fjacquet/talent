import { useTranslation } from 'react-i18next'

/** Until when a deleted family can be taken back, how, and how long the backups keep it. */
export function Restorable({ id, until }: { id: string; until: string }) {
  const { t, i18n } = useTranslation()
  const date = new Intl.DateTimeFormat(i18n.language, { dateStyle: 'long' }).format(new Date(until))
  return (
    <>
      <p>{t('deletedRestore', { date })}</p>
      <p>
        <code className="command">talent restore-space {id}</code>
      </p>
      <p>{t('deletedBackups')}</p>
    </>
  )
}
