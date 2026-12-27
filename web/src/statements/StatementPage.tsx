// One statement: what the bank says at both ends, what is ticked, and the gap between them.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronLeft, Lock } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate, useParams } from 'react-router'
import { api, ApiError } from '../api/client'
import { useBooks, useRefresh } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { canEdit } from '../operations/actions'
import { writtenDate } from '../operations/fields'
import { dayOf, operationTitle } from '../operations/OperationRow'
import { formatMoney } from '../money/money'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Confirm } from '../ui/Confirm'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { useAction } from '../ui/useAction'

type View = components['schemas']['StatementView']

export function StatementPage() {
  const { statement } = useParams()
  return <Screen key={statement} id={statement!} />
}

function Screen({ id }: { id: string }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const { id: accountId } = useParams()
  const { books, queries } = useBooks(space.id)
  const key = ['statement', space.id, id]
  const query = useQuery({
    queryKey: key,
    queryFn: async () => (await api.GET('/spaces/{space}/statements/{id}', { params: { path: { space: space.id, id } } })).data!,
  })
  const account = books?.accounts.get(accountId!)
  const gone = query.error instanceof ApiError && query.error.status === 404
  const view = query.data
  const back = (
    <Link to={`/accounts/${accountId}/statements`} className="back">
      <ChevronLeft aria-hidden="true" />
      {t('checkWithBank')}
    </Link>
  )
  if (!view || !books || gone) {
    return (
      <Page title={t('statement')}>
        {back}
        <Pending queries={[{ ...query, data: gone ? undefined : view }, ...queries]} />
      </Page>
    )
  }
  const done = view.state === 'done'
  const gap = view.gap.amount.replace(/^-/, '')
  const none = !/[1-9]/.test(gap)
  return (
    <Page
      title={t(done ? 'statementValidated' : 'statement', { date: writtenDate(view.to) })}
      eyebrow={account?.name}
      head={
        // Said as it changes, without cutting in.
        <p className="statement-gap" role="status" aria-atomic="true">
          <span>{t(none ? 'statementNoGap' : 'statementGap')}</span>
          <span className="hero-figure">
            <Money value={view.gap.amount} currency={view.gap.currency} signed={!none} emphasis />
          </span>
        </p>
      }
    >
      {back}
      <Card>
        <dl className="facts">
          {(
            [
              [t('statementOpening', { date: writtenDate(view.from) }), view.opening],
              [t('statementTicked'), view.ticked],
              [t('statementClosingOn', { date: writtenDate(view.to) }), view.closing],
            ] as const
          ).map(([label, amount]) => (
            <div key={label}>
              <dt>{label}</dt>
              <dd>{formatMoney(amount, i18n.language).replace('-', '−')}</dd>
            </div>
          ))}
        </dl>
      </Card>
      <Items view={view} books={books} editable={!done && canEdit(account)} queryKey={key} />
      {done ? <Locked view={view} /> : canEdit(account) && <Actions view={view} none={none} />}
    </Page>
  )
}

function Items({
  view,
  books,
  editable,
  queryKey,
}: {
  view: View
  books: NonNullable<ReturnType<typeof useBooks>['books']>
  editable: boolean
  queryKey: string[]
}) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const queries = useQueryClient()
  const [search, setSearch] = useState('')
  // The box answers at once; the figures wait for the server, which alone adds up.
  const [chosen, setChosen] = useState<Record<string, boolean>>({})
  const tick = useMutation({
    // One at a time, in the order of the taps.
    scope: { id: view.id },
    mutationFn: async (body: { operation_ids: string[]; ticked: boolean }) => {
      await queries.cancelQueries({ queryKey })
      const params = { path: { space: space.id, id: view.id } }
      return (await api.PUT('/spaces/{space}/statements/{id}/ticks', { params, body })).data!
    },
    onSuccess: (data) => queries.setQueryData(queryKey, data),
    onError: () => queries.invalidateQueries({ queryKey }),
    onSettled: () => {
      if (queries.isMutating() === 1) setChosen({})
    },
  })

  const fold = (text: string) => text.normalize('NFD').replace(/\p{M}/gu, '').toLocaleLowerCase(i18n.language)
  const rows = view.items.map((item) => {
    const o = item.operation
    const title = operationTitle(o, books.accounts, books.categories, t)
    const amount = formatMoney(o.amount, i18n.language).replace('-', '−')
    return { ...item, ticked: chosen[o.id] ?? item.ticked, title, amount, found: fold(`${title} ${o.note ?? ''} ${amount} ${o.amount.amount} ${writtenDate(dayOf(o))}`) }
  })
  const shown = rows.filter((r) => r.found.includes(fold(search.trim())))
  const ticked = rows.filter((r) => r.ticked).length

  return (
    <>
      {view.unlinked.length > 0 && (
        <>
          <h2>{t('statementUnlinked')}</h2>
          <p className="hint">{t('statementUnlinkedHint')}</p>
          <ul className="card list">
            {view.unlinked.map((line, i) => (
              <li key={i} className="statement-line">
                <span>
                  {line.text || t('statementNoText')}
                  <span className="hint">{writtenDate(line.date)}</span>
                </span>
                <Money value={line.amount.amount} currency={line.amount.currency} signed />
              </li>
            ))}
          </ul>
          <Link to={`/accounts/${view.account_id}/lines`} className="button plain">
            {t('linesTitle')}
          </Link>
        </>
      )}
      <h2>{t('statementOperations')}</h2>
      {view.items.length === 0 ? (
        <p className="card">{t('statementNoOperation')}</p>
      ) : (
        <>
          <p className="hint" role="status">
            {t('statementCount', { ticked, others: rows.length - ticked })}
          </p>
          <label className="field">
            <span>{t('statementSearch')}</span>
            <input type="search" value={search} maxLength={100} onChange={(event) => setSearch(event.target.value)} />
          </label>
          <ErrorMessage error={tick.error} />
          {shown.length === 0 ? (
            <p className="card">{t('noMatch')}</p>
          ) : (
            <ul className="card list statement-items" aria-label={t('statementOperations')}>
              {shown.map((r) => {
                const sub = [
                  writtenDate(dayOf(r.operation)),
                  r.partial && t('statementPartial'),
                  !r.ticked && t('statementNotOn'),
                ]
                  .filter(Boolean)
                  .join(' · ')
                const text = (
                  <>
                    <span className="who">{r.title}</span>
                    <span className="amount">{r.amount}</span>
                    <span className="sub">{sub}</span>
                  </>
                )
                return (
                  <li key={r.operation.id}>
                    {editable ? (
                      <label className="statement-item">
                        <input
                          type="checkbox"
                          checked={r.ticked}
                          onChange={(event) => {
                            const ticked = event.target.checked
                            setChosen((c) => ({ ...c, [r.operation.id]: ticked }))
                            tick.mutate({ operation_ids: [r.operation.id], ticked })
                          }}
                        />
                        {text}
                      </label>
                    ) : (
                      <Link to={`/operations/${r.operation.id}`} className="statement-item">
                        <Lock aria-hidden="true" />
                        {text}
                      </Link>
                    )}
                    {editable && r.partial && (
                      <Link to={`/operations/${r.operation.id}`} className="button link">
                        {t('splitTwo')} : {r.title}
                      </Link>
                    )}
                  </li>
                )
              })}
            </ul>
          )}
        </>
      )}
    </>
  )
}

function Actions({ view, none }: { view: View; none: boolean }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const navigate = useNavigate()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const [asking, setAsking] = useState<'adjust' | 'drop'>()
  const params = { path: { space: space.id, id: view.id } }
  const blocked = view.unlinked.length > 0 ? 'statementBlockedLines' : view.items.some((i) => i.ticked && i.partial) ? 'statementBlockedPartial' : !none ? 'statementBlockedGap' : undefined
  const gap = formatMoney(view.gap, i18n.language).replace('-', '−')
  return (
    <>
      <p className="hint">{blocked ? t(blocked) : t('statementValidateHint')}</p>
      <ErrorMessage error={error} />
      <Button
        variant="primary"
        isDisabled={!!blocked}
        isPending={busy}
        onPress={() =>
          run(async () => {
            try {
              await api.POST('/spaces/{space}/statements/{id}/close', { params })
            } finally {
              await refresh()
            }
          })
        }
      >
        {t('statementValidate')}
      </Button>
      {!none && <Button onPress={() => setAsking('adjust')}>{t('statementAdjust', { amount: gap })}</Button>}
      <p className="hint">{t('statementLater')}</p>
      <Button variant="link" className="danger" onPress={() => setAsking('drop')}>
        {t('statementDrop')}
      </Button>
      {asking === 'adjust' && (
        <Confirm
          title={t('statementAdjustTitle')}
          confirm={t('statementAdjust', { amount: gap })}
          onClose={() => setAsking(undefined)}
          onConfirm={async () => {
            try {
              await api.POST('/spaces/{space}/statements/{id}/adjust', { params, body: { amount: view.gap } })
            } finally {
              await refresh()
            }
            setAsking(undefined)
          }}
        >
          <p>{t('statementAdjustText', { date: writtenDate(view.to) })}</p>
        </Confirm>
      )}
      {asking === 'drop' && (
        <Confirm
          title={t('statementDropTitle')}
          confirm={t('statementDrop')}
          keep={t('keep')}
          onClose={() => setAsking(undefined)}
          onConfirm={async () => {
            await api.DELETE('/spaces/{space}/statements/{id}', { params })
            navigate(`/accounts/${view.account_id}/statements`, { replace: true })
            await refresh()
          }}
        >
          <p>{t('statementDropText')}</p>
        </Confirm>
      )}
    </>
  )
}

function Locked({ view }: { view: View }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const [asking, setAsking] = useState(false)
  return (
    <>
      <p className="hint">{t('statementLockedHint')}</p>
      {view.can_unlock && <Button onPress={() => setAsking(true)}>{t('statementUnlock')}</Button>}
      {asking && (
        <Confirm
          title={t('statementUnlockTitle')}
          confirm={t('statementUnlock')}
          keep={t('keep')}
          onClose={() => setAsking(false)}
          onConfirm={async () => {
            try {
              await api.POST('/spaces/{space}/statements/{id}/unlock', { params: { path: { space: space.id, id: view.id } } })
            } finally {
              await refresh()
            }
            setAsking(false)
          }}
        >
          <p>{t('statementUnlockText')}</p>
        </Confirm>
      )}
    </>
  )
}
