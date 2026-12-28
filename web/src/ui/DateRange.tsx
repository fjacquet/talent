import { useTranslation } from 'react-i18next'

/** « Du / Au »: a first and a last day, either of them may be left empty. */
export function DateRange({ from, to, set }: { from: string; to: string; set: (day: { from: string } | { to: string }) => void }) {
  const { t } = useTranslation()
  return (
    <>
      <label className="field">
        <span>{t('dateFrom')}</span>
        <input type="date" value={from} onChange={(event) => set({ from: event.target.value })} />
      </label>
      <label className="field">
        <span>{t('dateTo')}</span>
        <input type="date" value={to} onChange={(event) => set({ to: event.target.value })} />
      </label>
    </>
  )
}
