// The transfers whose two sides are in the books and are not tied: the sure ones in one press, the others one by one.
import { useQuery } from '@tanstack/react-query'
import { useId, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../api/client'
import { useBooks, useRefresh } from '../api/queries'
import { useSession } from '../auth/session'
import { writtenDate } from '../operations/fields'
import { useUndo } from '../operations/UndoDialog'
import { Page } from '../shell/Page'
import { useHere } from '../ui/BackLink'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { pairOf, sorted, type Proposal, type Side } from './model'

/** What the server ties in one action. */
const atOnce = 500
const refused = '/spaces/{space}/reconcile/refused/{one}/{two}'

type Books = NonNullable<ReturnType<typeof useBooks>['books']>

export function ReconcilePage() {
  const { t } = useTranslation()
  const { space } = useSession()
  const { books, queries } = useBooks(space.id)
  const refresh = useRefresh()
  const toast = useToast()
  const undo = useUndo()
  const { busy, error, run } = useAction()
  const path = { space: space.id }
  const list = useQuery({
    queryKey: ['reconcile', space.id],
    queryFn: async () => (await api.GET('/spaces/{space}/reconcile', { params: { path } })).data!.proposals,
  })

  // Whatever becomes of it, the list is read again: a refusal says that it was out of date.
  const act = (action: () => Promise<unknown>) =>
    void run(async () => {
      try {
        await action()
      } finally {
        await refresh()
      }
    })
  const tie = (pairs: ReturnType<typeof pairOf>[]) =>
    act(async () => {
      await api.POST('/spaces/{space}/reconcile', { params: { path }, body: { pairs } })
      toast({ message: t('reconcileTied', { count: pairs.length }), action: { label: t('undo'), run: undo } })
    })
  const refuse = (p: Proposal, right: string) => {
    const pair = { params: { path: { ...path, one: p.left.operation_id, two: right } } }
    act(async () => {
      await api.PUT(refused, pair)
      toast({ message: t('reconcileRefused'), action: { label: t('undo'), run: () => act(() => api.DELETE(refused, pair)) } })
    })
  }

  if (!books || !list.data)
    return (
      <Page title={t('reconcile')}>
        <Pending queries={[list, ...queries]} />
      </Page>
    )
  const { sure, doubts } = sorted(list.data)
  return (
    <Page title={t('reconcile')}>
      <ErrorMessage error={error} />
      {!list.data.length && (
        <Card className="empty">
          <h2>{t('reconcileNone')}</h2>
        </Card>
      )}
      {sure.length > 0 && (
        <Section title={t('reconcileSure', { count: sure.length })}>
          <Button variant="primary" isDisabled={busy} onPress={() => tie(sure.slice(0, atOnce).map((p) => pairOf(p)))}>
            {t('reconcileTieSure', { count: Math.min(sure.length, atOnce) })}
          </Button>
          <Rows list={sure} books={books} busy={busy} onTie={(pair) => tie([pair])} onRefuse={refuse} />
        </Section>
      )}
      {doubts.length > 0 && (
        <Section title={t('reconcileDoubts', { count: doubts.length })}>
          <p className="hint">{t('reconcileDoubtsHint')}</p>
          <Rows list={doubts} books={books} busy={busy} onTie={(pair) => tie([pair])} onRefuse={refuse} />
        </Section>
      )}
    </Page>
  )
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  const id = useId()
  return (
    <section aria-labelledby={id}>
      <h2 id={id}>{title}</h2>
      {children}
    </section>
  )
}

type RowProps = { books: Books; busy: boolean; onTie: (pair: ReturnType<typeof pairOf>) => void; onRefuse: (p: Proposal, right: string) => void }

const Rows = ({ list, ...rest }: RowProps & { list: Proposal[] }) => (
  <ul className="card list">
    {list.map((p) => (
      <Row key={p.left.operation_id} proposal={p} {...rest} />
    ))}
  </ul>
)

function Row({ proposal: p, books, busy, onTie, onRefuse }: RowProps & { proposal: Proposal }) {
  const { t } = useTranslation()
  const [chosen, setChosen] = useState(p.right[0].operation_id)
  const group = useId()
  const right = p.right.find((side) => side.operation_id === chosen) ?? p.right[0]
  const name = (id: string) => books.accounts.get(id)?.name ?? '?'
  const about = `${name(p.left.account_id)}, ${writtenDate(p.left.date)}`
  return (
    <li className="reconcile">
      <SideLine side={p.left} books={books} />
      {p.right.length === 1 ? (
        <SideLine side={right} books={books} />
      ) : (
        <fieldset>
          <legend className="hint">{t('reconcileWhich')}</legend>
          {p.right.map((side) => (
            <label key={side.operation_id} className="option">
              <input type="radio" name={group} checked={side === right} onChange={() => setChosen(side.operation_id)} />
              <SideLine side={side} books={books} />
            </label>
          ))}
        </fieldset>
      )}
      {right.fee && (
        <p className="hint">
          {t(p.kind === 'trade' ? 'reconcileFeeWithin' : 'reconcileFee')} <Money value={right.fee.amount} currency={right.fee.currency} />
        </p>
      )}
      {right.locked_account_id ? (
        <p className="hint">
          {t('reconcileLocked')} <Link to={`/accounts/${right.locked_account_id}/statements`}>{name(right.locked_account_id)}</Link>
        </p>
      ) : right.not_mine ? (
        <p className="hint">{t('error_import_of_another')}</p>
      ) : (
        !p.sure && (
          <Button isDisabled={busy} aria-label={t('reconcileTieNamed', { name: about })} onPress={() => onTie(pairOf(p, right.operation_id))}>
            {t('reconcileTie')}
          </Button>
        )
      )}
      <Button
        variant="link"
        isDisabled={busy}
        aria-label={t('reconcileRefuseNamed', { name: about })}
        onPress={() => onRefuse(p, right.operation_id)}
      >
        {t('reconcileRefuse')}
      </Button>
    </li>
  )
}

/** One side: its day, its account and its money, and what it is filed as when it is no transfer yet. */
function SideLine({ side, books }: { side: Side; books: Books }) {
  const { t } = useTranslation()
  const here = useHere()
  const filed = side.trade ? t(side.trade === 'buy' ? 'trade_buy' : 'trade_sell') : side.awaiting ? t('transfer') : (books.categories.get(side.category_id ?? '')?.name ?? t('noCategory'))
  return (
    <span className="reconcile-side">
      <span>
        <Link to={`/operations/${side.operation_id}`} state={here}>
          {books.accounts.get(side.account_id)?.name ?? '?'}
        </Link>
        <small className="hint">{[writtenDate(side.date), side.payee, filed].filter(Boolean).join(' · ')}</small>
      </span>
      <Money value={side.amount.amount} currency={side.amount.currency} signed />
    </span>
  )
}
