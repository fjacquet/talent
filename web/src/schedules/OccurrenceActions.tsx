// On one operation: repeat it, confirm it at what was really paid, or end its series from there.
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api, ApiError, type Operation } from '../api/client'
import { useRefresh } from '../api/queries'
import { useSession } from '../auth/session'
import { parseAmountInput } from '../lib/amountInput'
import { shiftDate, today } from '../lib/dateInput'
import { typed, writtenDate } from '../operations/fields'
import { dayOf } from '../operations/OperationRow'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { useAction } from '../ui/useAction'
import { RepeatDialog } from './RepeatDialog'

export function OccurrenceActions({ operation: o }: { operation: Operation }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const [asking, setAsking] = useState<'repeat' | 'amount'>()
  const [amount, setAmount] = useState('')
  const [unreadable, setUnreadable] = useState(false)
  const due = o.status === 'planned' && dayOf(o) <= shiftDate(today(), 1)
  const close = () => {
    setAsking(undefined)
    void refresh()
  }

  async function confirm() {
    const parsed = parseAmountInput(amount, o.amount.currency, o.amount.amount.startsWith('-') ? 'expense' : 'income')
    setUnreadable('error' in parsed)
    if ('error' in parsed) return
    await api.POST('/spaces/{space}/operations/{id}/{action}', {
      params: { path: { space: space.id, id: o.id, action: 'confirm' } },
      body: { version: o.version, amount: parsed.amount },
    })
    close()
  }

  // From this day of the series on; what is confirmed stays.
  async function endHere() {
    const list = (await api.GET('/spaces/{space}/schedules', { params: { path: { space: space.id } } })).data!.schedules
    const series = list.find((s) => s.id === o.schedule!.id)
    // Ended or out of reach since this screen was read: said, not silent.
    if (!series) throw new ApiError(404, 'not_found')
    await api.DELETE('/spaces/{space}/schedules/{id}', {
      params: { path: { space: space.id, id: series.id } },
      body: { version: series.version, from: o.schedule!.day },
    })
    await refresh()
  }

  return (
    <>
      {o.schedule && (
        <p className="hint">
          <Link to="/schedules">
            {t(o.schedule.day === dayOf(o) && !o.schedule.apart ? 'occurrenceOf' : 'occurrenceMoved', { date: writtenDate(o.schedule.day) })}
          </Link>
        </p>
      )}
      <div className="actions">
        {due && (
          <Button
            onPress={() => {
              setAmount(typed(o.amount.amount.replace('-', ''), i18n.language))
              setUnreadable(false)
              setAsking('amount')
            }}
          >
            {t('confirmOther')}
          </Button>
        )}
        {!o.schedule && !o.trade && o.status !== 'cancelled' && <Button onPress={() => setAsking('repeat')}>{t('repeat')}</Button>}
        {o.schedule && o.status === 'planned' && (
          <Button variant="link" className="danger" isDisabled={busy} onPress={() => void run(endHere)}>
            {t('deleteFollowing')}
          </Button>
        )}
      </div>
      {!asking && <ErrorMessage error={error} />}
      {asking === 'repeat' && <RepeatDialog operation={o} onClose={close} />}
      {asking === 'amount' && (
        <Dialog title={t('confirmOther')} onClose={close}>
          <form
            className="series-form"
            noValidate
            onSubmit={(event) => {
              event.preventDefault()
              void run(confirm)
            }}
          >
            <label className="field">
              <span>{t('paidAmount')}</span>
              <input inputMode="decimal" autoFocus value={amount} aria-invalid={unreadable || undefined} onChange={(e) => setAmount(e.target.value)} />
            </label>
            {unreadable && (
              <p className="error" role="alert">
                {t('repeatUnreadable')}
              </p>
            )}
            <ErrorMessage error={error} />
            <Button variant="primary" type="submit" isPending={busy}>
              {t('confirmPlanned')}
            </Button>
            <Button variant="link" onPress={close}>
              {t('close')}
            </Button>
          </form>
        </Dialog>
      )}
    </>
  )
}
