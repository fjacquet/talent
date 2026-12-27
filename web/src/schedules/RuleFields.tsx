// How often an operation comes back, and what happens when it does.
import { useTranslation } from 'react-i18next'
import { Details } from '../operations/fields'
import type { RuleDraft, Unit } from './model'

export const units: Unit[] = ['day', 'week', 'month', 'year']

export function RuleFields({ draft, onChange, invalid }: { draft: RuleDraft; onChange: (draft: RuleDraft) => void; invalid?: string }) {
  const { t } = useTranslation()
  const set = (change: Partial<RuleDraft>) => onChange({ ...draft, ...change })
  return (
    <>
      <label className="field">
        <span>{t('repeatEvery')}</span>
        <input inputMode="numeric" value={draft.every} aria-invalid={invalid === 'every' || undefined} onChange={(e) => set({ every: e.target.value })} />
      </label>
      <label className="field">
        <span>{t('repeatUnit')}</span>
        <select value={draft.unit} onChange={(e) => set({ unit: e.target.value as Unit })}>
          {units.map((unit) => (
            <option key={unit} value={unit}>
              {t(`unit_${unit}`)}
            </option>
          ))}
        </select>
      </label>
      <Details>
        <label className="field">
          <span>{t('repeatUntil')}</span>
          <input type="date" value={draft.until} aria-invalid={invalid === 'until' || undefined} onChange={(e) => set({ until: e.target.value })} />
        </label>
        <label className="field">
          <span>{t('repeatCount')}</span>
          <input inputMode="numeric" value={draft.count} aria-invalid={invalid === 'count' || undefined} onChange={(e) => set({ count: e.target.value })} />
        </label>
        <label className="field">
          <span>{t('repeatTolerance')}</span>
          <input inputMode="decimal" value={draft.tolerance} aria-invalid={invalid === 'tolerance' || undefined} onChange={(e) => set({ tolerance: e.target.value })} />
        </label>
        <label className="field">
          <span>{t('repeatRemind')}</span>
          <select value={draft.remind} onChange={(e) => set({ remind: Number(e.target.value) })}>
            {Array.from({ length: 15 }, (_, days) => (
              <option key={days} value={days}>
                {days ? t('remindDays', { count: days }) : t('remindSameDay')}
              </option>
            ))}
          </select>
        </label>
        <label className="check">
          <input type="checkbox" checked={draft.auto} onChange={(e) => set({ auto: e.target.checked })} />
          {t('repeatAuto')}
        </label>
      </Details>
    </>
  )
}
