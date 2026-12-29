// The quiet line under the amount: asked for after a pause, never blocking, never focused, and silent
// when the answer fails, is late, or there is no network.
import { useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../api/client'
import { useSession } from '../auth/session'
import { dateText, shiftDate } from '../lib/dateInput'
import { formatMoney, type Money } from '../money/money'
import { alike, unusual } from './alike'

const pause = 500

/** The value once it has not changed for a moment; undefined before. */
function useSettled(value: string) {
  const [settled, setSettled] = useState('')
  useEffect(() => {
    const timer = setTimeout(() => setSettled(value), pause)
    return () => clearTimeout(timer)
  }, [value])
  return settled === value ? value : undefined
}

export function AlikeHint({ entry, except, usual }: {
  /** What is typed, once all of it can be read and there is network. */
  entry?: { account: string; amount: Money; date: string }
  /** The operation being changed, and the one this form saves. */
  except: (string | undefined)[]
  usual?: Money[]
}) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const settled = useSettled(entry ? `${entry.account} ${entry.amount.amount} ${entry.date}` : '')
  const asked = settled ? entry : undefined
  const found = useQuery({
    queryKey: ['operations', space.id, 'alike', settled],
    enabled: !!asked,
    retry: false,
    queryFn: async () => {
      const amount = asked!.amount.amount.replace('-', '')
      const query = { account: asked!.account, amount_gte: amount, amount_lte: amount, from: shiftDate(asked!.date, -3), to: shiftDate(asked!.date, 3) }
      return (await api.GET('/spaces/{space}/operations', { params: { path: { space: space.id }, query } })).data!
    },
  })
  const same = asked && found.data && alike(asked.amount, found.data.operations, except)
  const often = asked && !same ? unusual(asked.amount, usual) : undefined
  const money = (m: Money) => formatMoney({ ...m, amount: m.amount.replace('-', '') }, i18n.language)
  const on = same && (same.operated_on ?? same.booked_on)!
  return (
    // Always there, so that a screen reader hears what comes into it.
    <div className="entry-hint" role="status">
      {same && (
        <p>
          <Link to={`/operations/${same.id}`}>
            {t(same.state === 'planned' ? 'alikePlanned' : 'alikeEntered', {
              date: dateText(on!, i18n.language, { day: 'numeric', month: 'long' }),
              what: [same.payee, money(same.amount)].filter(Boolean).join(', '),
              interpolation: { escapeValue: false },
            })}
          </Link>
        </p>
      )}
      {often && <p>{t('unusualAmount', { amount: money(often), interpolation: { escapeValue: false } })}</p>}
    </div>
  )
}
