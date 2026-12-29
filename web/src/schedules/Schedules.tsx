// « Échéances » : what is late, what comes, month by month, and the series behind it.
import { useQuery } from '@tanstack/react-query'
import { ChevronRight, Plus } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import { useBooks, useRefresh } from '../api/queries'
import { useSession } from '../auth/session'
import { dateText, shiftDate, today } from '../lib/dateInput'
import { NetworkLink, useOffline } from '../offline/Offline'
import { canEdit } from '../operations/actions'
import { writtenDate } from '../operations/fields'
import { dayOf, OperationDays, operationTitle } from '../operations/OperationRow'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { useAction } from '../ui/useAction'
import { byMonth, isLate, type Schedule } from './model'
import { usePlanned, useRegulars } from './queries'
import { said, SeriesDialog } from './SeriesDialog'

export function Schedules() {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const { books, queries } = useBooks(space.id)
  const offline = useOffline()
  const planned = usePlanned(space.id)
  const regulars = useRegulars(space.id).data?.regulars.length
  const now = today()
  const series = useQuery({
    queryKey: ['schedules', space.id, now],
    queryFn: async () =>
      (await api.GET('/spaces/{space}/schedules', { params: { path: { space: space.id }, query: { until: shiftDate(now, 365) } } })).data!.schedules,
  })
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const [open, setOpen] = useState<Schedule>()
  // As first read for this visit, and kept: what is typed is not taken away by a later reading.
  const [opened, setOpened] = useState<Schedule>()
  const fresh = series.isFetchedAfterMount && !series.error
  const current = fresh ? series.data?.find((s) => s.id === open?.id && !s.ended) : undefined
  if (current && !opened) setOpened(current)
  const close = () => {
    setOpen(undefined)
    setOpened(undefined)
  }

  if (!books || !planned.data) {
    return (
      <Page title={t('schedules')}>
        <Pending queries={[planned, ...queries]} />
      </Page>
    )
  }
  const list = planned.data.operations
  const late = list.filter((o) => isLate(o, now)).reverse()
  const title = (s: Schedule) =>
    s.payee ||
    (s.to_account_id
      ? t('transferTo', { account: books.accounts.get(s.to_account_id)?.name })
      : (books.categories.get(s.splits?.[0]?.category_id ?? '')?.name ?? t('noCategory')))
  const later = (series.data ?? []).flatMap((s) => s.later.map((day) => ({ day, series: s })))
  // One that has ended repeats nothing: what it wrote is above.
  const repeating = series.data?.filter((s) => !s.ended) ?? []
  const monthName = (month: string) => dateText(`${month}-01`, i18n.language, { month: 'long', year: 'numeric' })
  const rows = { today: now, space: space.id, accounts: books.accounts, categories: books.categories }
  const upcoming = byMonth(
    list.filter((o) => !isLate(o, now)),
    [],
  )
  const first = upcoming[0]?.operations[0]
  const far = [...later].sort((a, b) => a.day.localeCompare(b.day))[0]
  const signed = (s: Schedule) => (s.to_account_id ? `-${s.amount.amount}` : s.amount.amount)
  // A series is written some weeks ahead only: a day still computed may come before one planned by hand.
  const next = first && !(far && far.day < dayOf(first))
    ? { name: operationTitle(first, books.accounts, books.categories, t), day: dayOf(first), amount: first.amount }
    : far && { name: title(far.series), day: far.day, amount: { amount: signed(far.series), currency: far.series.amount.currency } }
  const head = next && (
    <>
      <p className="eyebrow">{t('nextSchedule')}</p>
      <p>
        <strong>{next.name}</strong> · {dateText(next.day, i18n.language, { weekday: 'long', day: 'numeric', month: 'long' })}
      </p>
      <p className="hero-figure">
        <Money value={next.amount.amount} currency={next.amount.currency} signed emphasis />
      </p>
    </>
  )

  return (
    <Page
      title={t('schedules')}
      head={head}
      actions={[{ label: t('newSchedule'), icon: Plus, to: '/operations/new?repeat=month', disabled: offline }]}
    >
      <div className="columns wide">
        <div className="stack">
          {late.length > 0 && (
            <section aria-labelledby="late">
              <h2 id="late" className="late">
                {t('late')}
              </h2>
              <OperationDays operations={late} {...rows} />
            </section>
          )}
          {upcoming.map((m) => (
            <section key={m.month}>
              <h2>{monthName(m.month)}</h2>
              <OperationDays operations={m.operations} {...rows} />
            </section>
          ))}
          {list.length === 0 && later.length === 0 && (
            <Card className="empty">
              <h2>{t('noSchedule')}</h2>
              <p>{t('noScheduleText')}</p>
            </Card>
          )}

        </div>
        <div className="stack">
          <h2>{t('series')}</h2>
          {offline && !series.data ? (
            <p className="hint">{t('needsNetwork')}</p>
          ) : !series.data ? (
            <Pending queries={[series]} />
          ) : repeating.length === 0 ? (
            <p className="hint">{t('noSeries')}</p>
          ) : (
            <ul className="card list lines" aria-label={t('series')}>
              {repeating.map((s) => {
                const editable = canEdit(books.accounts.get(s.account_id)) && (!s.to_account_id || canEdit(books.accounts.get(s.to_account_id)))
                const rhythm = t(`rhythm_${s.unit}`, { count: s.every })
                return (
                  <li key={s.id}>
                    <span>
                      {editable ? (
                        <Button variant="link" className="series-name" isDisabled={offline} onPress={() => setOpen(s)}>
                          {title(s)}
                        </Button>
                      ) : (
                        title(s)
                      )}
                      <small className="hint">
                        {[rhythm, books.accounts.get(s.account_id)?.name, s.until && t('repeatEnds', { date: writtenDate(s.until) })].filter(Boolean).join(' · ')}
                      </small>
                      {s.stopped && (
                        <>
                          <small className="error">{t('toResume')}</small>
                          {editable && (
                            <Button
                              isDisabled={busy || offline}
                              onPress={() =>
                                void run(async () => {
                                  try {
                                    await api.PATCH('/spaces/{space}/schedules/{id}', { params: { path: { space: space.id, id: s.id } }, body: said(s) })
                                  } finally {
                                    await refresh()
                                  }
                                })
                              }
                            >
                              {t('resume')}
                            </Button>
                          )}
                        </>
                      )}
                    </span>
                    <Money value={s.amount.amount} currency={s.amount.currency} signed />
                  </li>
                )
              })}
            </ul>
          )}
          <ErrorMessage error={error} />
          <NetworkLink to="/schedules/regular">
            {t('regulars')}
            {!!regulars && ` (${regulars})`}
            <ChevronRight aria-hidden="true" />
          </NetworkLink>
          {later.length > 0 && (
            <details className="later">
              <summary>{t('laterList')}</summary>
              {byMonth([], later).map((m) => (
                <section key={m.month}>
                  <h2>{monthName(m.month)}</h2>
                  <ul className="card list lines">
                    {m.later.map(({ day, series: s }) => (
                      <li key={`${s.id}-${day}`}>
                        <span>
                          {title(s)}
                          <small className="hint">{[writtenDate(day), books.accounts.get(s.account_id)?.name].join(' · ')}</small>
                        </span>
                        <Money value={signed(s)} currency={s.amount.currency} signed />
                      </li>
                    ))}
                  </ul>
                </section>
              ))}
            </details>
          )}
        </div>
      </div>
      {open &&
        (opened ? (
          <SeriesDialog series={opened} title={title(opened)} categories={[...books.categories.values()]} onClose={close} />
        ) : (
          <Dialog title={title(open)} onClose={close}>
            {fresh ? (
              // Stopped or deleted by somebody else since the list was read.
              <>
                <p>{t('error_gone')}</p>
                <Button onPress={close}>{t('close')}</Button>
              </>
            ) : (
              // A failed reading says so, and is tried again.
              <Pending queries={[{ ...series, data: undefined }]} />
            )}
          </Dialog>
        ))}
    </Page>
  )
}
