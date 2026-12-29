// « Si la paie s'arrête »: how long the money at hand lasts, with a slider on what one would keep spending.
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import { useSession } from '../auth/session'
import { dateText, shiftMonth, today } from '../lib/dateInput'
import { Card } from '../ui/Card'
import { Money } from '../ui/Money'
import { useWide } from '../ui/useWide'
import { runway, type Rhythm } from './lasting'

export const rhythmQuery = (space: string) => ({
  queryKey: ['rhythm', space],
  queryFn: async () => (await api.GET('/spaces/{space}/reports/rhythm', { params: { path: { space } } })).data!.currencies,
})

/** Beyond, the exact number says nothing more. */
const many = 60

export function Runway() {
  const { space } = useSession()
  const all = useQuery(rhythmQuery(space.id)).data ?? []
  // A currency without enough months is told only when none has them.
  const known = all.filter((r) => r.fixed)
  const rhythms = known.length ? known : all.slice(0, 1)
  return rhythms.map((r) => <Line key={r.currency} rhythm={r} several={rhythms.length > 1} />)
}

function Line({ rhythm, several }: { rhythm: Rhythm; several: boolean }) {
  const { t, i18n } = useTranslation()
  const wide = useWide()
  const [kept, setKept] = useState(100)
  const { currency } = rhythm
  const lasts = runway(rhythm, kept)
  const money = (value: string) => <Money value={value} currency={currency} />
  const title = <h2>{several ? `${t('runway')} (${currency})` : t('runway')}</h2>
  if (!lasts) {
    return (
      <Card className="runway">
        {title}
        <p className="hint">{t('runwayTooShort')}</p>
      </Card>
    )
  }
  const { months } = lasts
  const calculation = (
    <dl className="facts">
      <div>
        <dt>{t('runwayAtHand')}</dt>
        <dd>{money(rhythm.at_hand.amount)}</dd>
      </div>
      <div>
        <dt>{t('committed_fixed')}</dt>
        <dd>{money(rhythm.fixed!.amount)}</dd>
      </div>
      <div>
        <dt>{t('committed_adjustable')}</dt>
        <dd>{money(lasts.adjusted.toFixed())}</dd>
      </div>
      {/[1-9]/.test(rhythm.loans!.amount) && (
        <div>
          <dt>{t('runwayLoans')}</dt>
          <dd>{money(rhythm.loans!.amount)}</dd>
        </div>
      )}
      <div>
        <dt>{t('runwayMonth')}</dt>
        <dd>
          <strong>{money(lasts.month.toFixed())}</strong>
        </dd>
      </div>
    </dl>
  )
  return (
    <Card className="runway">
      <div>
        {title}
        <p className="runway-answer" aria-live="polite">
          {months === undefined || months >= many ? (
            t('runwayMany', { years: many / 12 })
          ) : months === 0 ? (
            t('runwayNone')
          ) : (
            <>
              <strong>{t('runwayMonths', { count: months })}</strong>{' '}
              {t('runwayUntil', { month: dateText(shiftMonth(today(), months), i18n.language, { month: 'long', year: 'numeric' }) })}
            </>
          )}
        </p>
        <label className="field">
          <span>{t('runwayKept', { share: kept })}</span>
          <input type="range" min={0} max={100} step={10} value={kept} onChange={(event) => setKept(Number(event.target.value))} />
        </label>
        <p className="hint">{t('runwayHint', { count: rhythm.months })}</p>
        {rhythm.months < 12 && <p className="hint">{t('runwayYearly')}</p>}
      </div>
      {wide ? (
        calculation
      ) : (
        <details>
          <summary>{t('runwayHow')}</summary>
          {calculation}
        </details>
      )}
    </Card>
  )
}
