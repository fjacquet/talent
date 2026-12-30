// One statement: what the bank says at both ends, what is ticked, and the gap between them.
import { useQuery } from '@tanstack/react-query'
import { ChevronLeft, Lock } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate, useParams, useLocation } from 'react-router'
import { api, ApiError } from '../api/client'
import { useBooks, useRefresh } from '../api/queries'
import { useSession } from '../auth/session'
import { canEdit } from '../operations/actions'
import { writtenDate } from '../operations/fields'
import { formatMoney } from '../money/money'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Confirm } from '../ui/Confirm'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { useAction } from '../ui/useAction'
import { useWide } from '../ui/useWide'
import { SideBySide } from './SideBySide'
import { useItems, type Books, type View } from './items'
import { checkable } from './checkable'
import { BackLink } from '../ui/BackLink'

type Asked = 'adjust' | 'drop' | 'unlock'
type Question = { asking?: Asked; setAsking: (asked?: Asked) => void }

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
  const wide = useWide()
  // Here, so that an open question stays open when the window changes of layout.
  const [asking, setAsking] = useState<Asked>()
  const query = useQuery({
    queryKey: key,
    queryFn: async () => (await api.GET('/spaces/{space}/statements/{id}', { params: { path: { space: space.id, id } } })).data!,
  })
  const account = books?.accounts.get(accountId!)
  const gone = query.error instanceof ApiError && query.error.status === 404
  const view = query.data
  const back = (
    <BackLink>
      <Link to={`/accounts/${accountId}/statements`} className="back">
        <ChevronLeft aria-hidden="true" />
        {t('checkWithBank')}
      </Link>
    </BackLink>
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
  const editable = !done && canEdit(account)
  // Said as it changes, without cutting in.
  const said = (
    <p className="statement-gap" role="status" aria-atomic="true">
      <span>{t(none ? 'statementNoGap' : 'statementGap')}</span>
      <span className="hero-figure">
        <Money value={view.gap.amount} currency={view.gap.currency} signed={!none} emphasis />
      </span>
    </p>
  )
  const facts = (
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
  )
  const question = { asking, setAsking }
  const actions = done ? <Locked view={view} {...question} /> : canEdit(account) && <Actions view={view} none={none} adjustable={!!account && checkable(account)} short={wide} {...question} />
  return (
    <Page title={t(done ? 'statementValidated' : 'statement', { date: writtenDate(view.to) })} eyebrow={account?.name} head={wide ? back : said}>
      {!wide && back}
      {wide ? (
        <SideBySide view={view} books={books} editable={editable} queryKey={key}>
          {facts}
          {said}
          <div className="bench-actions">{actions}</div>
        </SideBySide>
      ) : (
        <>
          <Card>{facts}</Card>
          <Items view={view} books={books} editable={editable} queryKey={key} />
          {actions}
        </>
      )}
    </Page>
  )
}

function Items({ view, books, editable, queryKey }: { view: View; books: Books; editable: boolean; queryKey: string[] }) {
  const { state } = useLocation()
  const { t } = useTranslation()
  const { rows, shown, ticked, search, setSearch, tick, mark } = useItems(view, books, queryKey)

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
          <Link to={`/accounts/${view.account_id}/lines`} state={state} className="button plain">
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
                const text = (
                  <>
                    <span className="who">{r.title}</span>
                    <span className="amount">{r.amount}</span>
                    <span className="sub">{r.sub}</span>
                  </>
                )
                return (
                  <li key={r.operation.id}>
                    {editable ? (
                      <label className="statement-item">
                        <input
                          type="checkbox"
                          checked={r.ticked}
                          onChange={(event) => mark(r.operation.id, event.target.checked)}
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

function Actions({ view, none, adjustable, short, asking, setAsking }: { view: View; none: boolean; adjustable: boolean; short: boolean } & Question) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const navigate = useNavigate()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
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
      {!none && adjustable && <Button onPress={() => setAsking('adjust')}>{t('statementAdjust', { amount: gap })}</Button>}
      {!short && <p className="hint">{t('statementLater')}</p>}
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

function Locked({ view, asking, setAsking }: { view: View } & Question) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  return (
    <>
      <p className="hint">{t('statementLockedHint')}</p>
      {view.can_unlock && <Button onPress={() => setAsking('unlock')}>{t('statementUnlock')}</Button>}
      {asking === 'unlock' && (
        <Confirm
          title={t('statementUnlockTitle')}
          confirm={t('statementUnlock')}
          keep={t('keep')}
          onClose={() => setAsking(undefined)}
          onConfirm={async () => {
            try {
              await api.POST('/spaces/{space}/statements/{id}/unlock', { params: { path: { space: space.id, id: view.id } } })
            } finally {
              await refresh()
            }
            setAsking(undefined)
          }}
        >
          <p>{t('statementUnlockText')}</p>
        </Confirm>
      )}
    </>
  )
}
