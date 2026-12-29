// One operation: what it is, what may be done with it, and what happened to it.
import { useQuery } from '@tanstack/react-query'
import { ArrowDown, ChevronLeft } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useLocation, useNavigate, useParams } from 'react-router'
import { api, ApiError, type Operation } from '../api/client'
import { membersQuery, useBooks, useRefresh } from '../api/queries'
import type { components, paths } from '../api/schema'
import { useSession } from '../auth/session'
import { regional } from '../i18n'
import { dateText, shiftDate, today } from '../lib/dateInput'
import { ClaimPart } from '../claims/ClaimPart'
import { BankActions } from '../linking/BankActions'
import { isZero } from '../linking/queries'
import { formatMoney, type Money as Amount } from '../money/money'
import { useOffline } from '../offline/Offline'
import { ProjectChoice, ProjectName } from '../projects/ProjectChoice'
import { RuleDialog, type Rule } from '../rules/Rules'
import { ruleText } from '../rules/ruleText'
import { OccurrenceActions } from '../schedules/OccurrenceActions'
import { Page } from '../shell/Page'
import { BackLink } from '../ui/BackLink'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Confirm } from '../ui/Confirm'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { canEdit, transition, type Action } from './actions'
import { DeleteDialog } from './DeleteDialog'
import { flags, type Flags } from './entry'
import { BudgetFlags, Details, writtenDate } from './fields'
import { dayOf, operationTitle } from './OperationRow'
import { useUndo } from './UndoDialog'

type Entry = components['schemas']['Entry']
type Books = NonNullable<ReturnType<typeof useBooks>['books']>

export function OperationDetail() {
  const { id } = useParams()
  return <Detail key={id} id={id!} />
}

const useFromList = () => (useLocation().state as { fromList?: boolean } | null)?.fromList

function Back() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const fromList = useFromList()
  return (
    <Link
      to="/operations"
      className="back"
      // The way the browser goes, so that the list is where it was.
      onClick={(event) => {
        if (!fromList) return
        event.preventDefault()
        navigate(-1)
      }}
    >
      <ChevronLeft aria-hidden="true" />
      {t('navOperations')}
    </Link>
  )
}

function Detail({ id }: { id: string }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const { books, queries } = useBooks(space.id)
  const query = useQuery({
    queryKey: ['operation', space.id, id],
    queryFn: async () => (await api.GET('/spaces/{space}/operations/{id}', { params: { path: { space: space.id, id } } })).data!,
  })
  const o = query.data
  // Gone or out of reach: an earlier answer is not shown as if it were still so. Another failure
  // leaves what is there, which the shell says may be old.
  const gone = query.error instanceof ApiError && (query.error.status === 404 || query.error.status === 410)
  if (!o || !books || gone) {
    return (
      <Page title={t('operation')}>
        <BackLink>
          <Back />
        </BackLink>
        <Pending queries={[{ ...query, data: gone ? undefined : o }, ...queries]} />
      </Page>
    )
  }
  const day = dateText(dayOf(o), i18n.language, { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' })
  const account = books.accounts.get(o.account_id)
  return (
    <Page
      title={operationTitle(o, books.accounts, books.categories, t)}
      head={
        <>
          <p className="hero-figure">
            <Money value={o.amount.amount} currency={o.amount.currency} signed emphasis />
          </p>
          <p>{[day.charAt(0).toLocaleUpperCase() + day.slice(1), account?.name, t(`status_${o.status}`)].join(' · ')}</p>
        </>
      }
    >
      <BackLink>
        <Back />
      </BackLink>
      <Content operation={o} books={books} />
      {canEdit(account) && <LineOptions operation={o} books={books} />}
      <Actions operation={o} editable={canEdit(account)} />
      <ClaimPart operation={o} editable={canEdit(account)} />
      {canEdit(account) && <Always operation={o} />}
      {canEdit(account) && <Schedule operation={o} />}
      <History id={id} books={books} />
    </Page>
  )
}

function Content({ operation: o, books }: { operation: Operation; books: Books }) {
  const { t, i18n } = useTranslation()
  const { transfer } = o
  const out = o.amount.amount.startsWith('-')
  const lines = o.splits.filter((s) => s.kind !== 'transfer')
  const category = (line: Operation['splits'][number]) =>
    line.kind === 'trade' ? t('tradeMoney') : line.kind === 'adjustment' ? t('adjustment') : (books.categories.get(line.category_id ?? '')?.name ?? t('noCategory'))
  const money = (m: Amount) => <Money value={m.amount} currency={m.currency} signed />

  let sides: { label: string; name: string; amount?: Amount }[] = []
  if (transfer) {
    const own = { name: books.accounts.get(o.account_id)?.name ?? '', amount: o.amount }
    const other = {
      name:
        transfer.counterpart === 'awaited' ? t('awaited') : (books.accounts.get(transfer.counterpart)?.name ?? t('notShared')),
      amount: transfer.counterpart_amount,
    }
    const [from, to] = out ? [own, other] : [other, own]
    sides = [
      { label: t('from'), ...from },
      { label: t('to'), ...to },
    ]
  }

  return (
    <>
      {transfer && (
        <Card className="sides">
          {sides.map((side, i) => (
            <div key={side.label}>
              {i === 1 && <ArrowDown aria-hidden="true" />}
              <span className="hint">{side.label}</span>
              <p>{side.name}</p>
              {side.amount && money(side.amount)}
            </div>
          ))}
          {transfer.rate && (
            <p className="hint">
              {t('rate')} : {new Intl.NumberFormat(i18n.language, { maximumSignificantDigits: 5 }).format(transfer.rate as `${number}`)}
            </p>
          )}
        </Card>
      )}
      {(!transfer || lines.length > 0) && (
        <ul className="card list lines" aria-label={t(transfer ? 'fee' : 'category')}>
          {lines.map((line) => (
            <li key={line.id}>
              <span>
                {category(line)}
                <small className="hint">
                  {[
                    line.refund && t('refund'),
                    line.note,
                    line.excluded && t('excludedLine'),
                    !line.excluded && line.budget_shift && t(line.budget_shift < 0 ? 'shiftedBefore' : 'shiftedAfter'),
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                </small>
              </span>
              {money(line.amount)}
            </li>
          ))}
        </ul>
      )}
      {o.bank && (
        <Card>
          <dl className="facts">
            <div>
              <dt>{t('bankText')}</dt>
              <dd>{o.bank.text || '—'}</dd>
            </div>
          </dl>
          <p className="hint">
            {o.bank.file_name && o.bank.date ? t('bankLinkedFile', { file: o.bank.file_name, date: writtenDate(o.bank.date) }) : t('bankLinked')}
          </p>
          {o.bank.lines.length > 1 && (
            <ul className="list lines" aria-label={t('bankText')}>
              {o.bank.lines.map((line) => (
                <li key={line.id}>
                  <span>
                    {writtenDate(line.date)}
                    <small className="hint">{line.text}</small>
                  </span>
                  {money(line.amount)}
                </li>
              ))}
            </ul>
          )}
          {!isZero(o.bank.left) && <p>{t('bankLeft', { amount: formatMoney(o.bank.left, i18n.language).replace('-', '−') })}</p>}
        </Card>
      )}
      {(o.note || o.value_on || o.original || o.project_id) && (
        <Card>
          <dl className="facts">
            {o.note && (
              <div>
                <dt>{t('note')}</dt>
                <dd>{o.note}</dd>
              </div>
            )}
            {o.project_id && (
              <div>
                <dt>{t('project')}</dt>
                <dd>
                  <Link to={`/projects/${o.project_id}`}>
                    <ProjectName id={o.project_id} />
                  </Link>
                </dd>
              </div>
            )}
            {o.value_on && (
              <div>
                <dt>{t('valueDate')}</dt>
                <dd>{writtenDate(o.value_on)}</dd>
              </div>
            )}
            {o.original && (
              <div>
                <dt>{t('originalAmount')}</dt>
                <dd>{formatMoney(o.original, i18n.language)}</dd>
              </div>
            )}
          </dl>
        </Card>
      )}
    </>
  )
}

/** Behind « Plus »: what each category line counts in. */
function LineOptions({ operation: o, books }: { operation: Operation; books: Books }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const offline = useOffline()
  const { busy, error, run } = useAction()
  const lines = o.splits.filter((s) => s.kind === 'category')
  if (!lines.length || offline) return null

  const change = (part: Omit<paths['/spaces/{space}/operations/{id}']['patch']['requestBody']['content']['application/json'], 'version'>) =>
    run(async () => {
      try {
        await api.PATCH('/spaces/{space}/operations/{id}', {
          params: { path: { space: space.id, id: o.id } },
          body: { version: o.version, ...part },
        })
      } catch (failure) {
        throw failure instanceof ApiError && failure.current ? new ApiError(409, 'changed_meanwhile') : failure
      } finally {
        await refresh()
      }
    })
  const set = (id: string, part: Flags) =>
    change({
      splits: o.splits.map((s) => {
        const next = s.id === id ? { ...s, ...part } : s
        return {
          // A line of the money of a movement has no option: such an operation has no category line.
          kind: next.kind as Exclude<typeof next.kind, 'trade'>,
          ...(next.kind === 'category' && { category_id: next.category_id ?? null }),
          amount: next.amount,
          refund: next.refund,
          ...(next.note && { note: next.note }),
          ...flags(next),
        }
      }),
    })

  return (
    <Details>
      {!o.transfer && (
        <ProjectChoice value={o.project_id ?? ''} currency={o.amount.currency} disabled={busy} onChange={(id) => void change({ project_id: id || null })} />
      )}
      {lines.map((line) => (
        <fieldset key={line.id} className="ticks" disabled={busy}>
          <legend>
            {books.categories.get(line.category_id ?? '')?.name ?? t('noCategory')} <Money value={line.amount.amount} currency={line.amount.currency} signed />
          </legend>
          <BudgetFlags excluded={!!line.excluded} shift={line.budget_shift ?? 0} onChange={(chosen) => void set(line.id, chosen)} />
        </fieldset>
      ))}
      <ErrorMessage error={error} />
    </Details>
  )
}

function Actions({ operation: o, editable }: { operation: Operation; editable: boolean }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const navigate = useNavigate()
  const fromList = useFromList()
  const refresh = useRefresh()
  const toast = useToast()
  const undo = useUndo()
  const { busy, error, run } = useAction()
  const [asking, setAsking] = useState<'delete' | 'unlink'>()
  const offline = useOffline()
  if (!editable) return null
  // None of these can wait in the queue.
  if (offline) {
    return (
      <>
        <div className="actions">
          <Button isDisabled>{t('edit')}</Button>
          <Button isDisabled>{t('delete')}</Button>
        </div>
        <p className="hint">{t('needsNetwork')}</p>
      </>
    )
  }
  // A dialog that was refused showed an old version: what holds now is asked for as it closes.
  const close = () => {
    setAsking(undefined)
    void refresh()
  }
  const locked = o.status === 'locked'
  // As transitions.md has it: cleared or locked, an operation is neither cancelled nor deleted.
  const held = locked || o.status === 'cleared' || !!o.bank
  // A day of margin, as the server allows for a phone that is wrong or abroad.
  const due = dayOf(o) <= shiftDate(today(), 1)
  const button = (action: Action, label: string) => (
    <Button
      isDisabled={busy}
      onPress={() =>
        void run(async () => {
          try {
            await transition(space.id, o, action)
          } finally {
            await refresh()
          }
        })
      }
    >
      {t(label)}
    </Button>
  )
  return (
    <>
      <div className="actions">
        {/* The money of a movement is changed through it alone. */}
        {o.trade && (
          <Link to={`/accounts/${o.account_id}/trade/${o.trade.id}?holding=${o.trade.holding_id}`} className="button plain">
            {t('seeTrade')}
          </Link>
        )}
        {/* A dividend keeps what says nothing of the movement: its category, payee and note. */}
        {(!o.trade || o.trade.kind === 'dividend') && (
          <Link to={`/operations/${o.id}/edit`} className="button plain">
            {t('edit')}
          </Link>
        )}
        {!o.transfer && !o.trade && (
          <Link to={`/operations/new?copy=${o.id}`} className="button plain">
            {t('duplicate')}
          </Link>
        )}
        {o.status === 'planned' && due && button('confirm', 'confirmPlanned')}
        {o.status === 'entered' && button('clear', 'markCleared')}
        {o.status === 'cleared' && !o.bank && button('unclear', 'markUncleared')}
        {o.bank && !locked && <BankActions operation={o} />}
        {!o.trade && (o.status === 'cancelled' ? button('restore', 'restore') : !held && button('cancel', 'markCancelled'))}
        {o.transfer?.state === 'complete' && <Button onPress={() => setAsking('unlink')}>{t('unlink')}</Button>}
        {!held && !o.trade && (
          <Button variant="link" className="danger" onPress={() => setAsking('delete')}>
            {t('delete')}
          </Button>
        )}
      </div>
      {held && !locked && <p className="hint">{t(o.bank ? 'detachFirst' : 'unclearFirst')}</p>}
      {locked && <p className="hint">{t('lockedText')}</p>}
      <ErrorMessage error={error} />
      {asking === 'unlink' && (
        <Confirm
          title={t('unlinkTitle')}
          confirm={t('unlink')}
          keep={t('keep')}
          onClose={close}
          onConfirm={async () => {
            try {
              await api.POST('/spaces/{space}/operations/{id}/unlink', { params: { path: { space: space.id, id: o.id } }, body: { version: o.version } })
            } catch (failure) {
              throw failure instanceof ApiError && failure.current ? new ApiError(409, 'changed_meanwhile') : failure
            }
            close()
          }}
        >
          <p>{t('unlinkText')}</p>
        </Confirm>
      )}
      {asking === 'delete' && (
        <DeleteDialog
          operation={o}
          onClose={close}
          onDeleted={(count) => {
            toast({ message: t('deleted', { count }), action: { label: t('undo'), run: undo } })
            // Away first: asked again here, the operation is gone.
            if (fromList) navigate(-1)
            else navigate('/operations')
            void refresh()
          }}
        />
      )}
    </>
  )
}

/** A rule made from this operation, when it is a plain one. */
function Always({ operation: o }: { operation: Operation }) {
  const { t } = useTranslation()
  const offline = useOffline()
  const [start, setStart] = useState<Rule>()
  const [line, ...others] = o.splits
  const text = ruleText(o.payee, o.bank?.text)
  if (offline || !text || others.length || line?.kind !== 'category' || o.trade) return null
  return (
    <>
      <Button
        variant="link"
        onPress={() =>
          setStart({
            text,
            sense: o.amount.amount.startsWith('-') ? 'expense' : 'income',
            ...(o.payee && { payee: o.payee }),
            ...(line.category_id && { category_id: line.category_id }),
            ...(line.excluded && { excluded: true }),
          })
        }
      >
        {t('ruleAlways')}
      </Button>
      {start && <RuleDialog start={start} onClose={() => setStart(undefined)} />}
    </>
  )
}

// Neither can wait in the queue.
function Schedule({ operation }: { operation: Operation }) {
  return useOffline() ? null : <OccurrenceActions operation={operation} />
}

/** « 26.12.2026, 12:03 » */
function moment(at: string, language: string) {
  const date = new Date(at)
  if (language !== 'fr') return new Intl.DateTimeFormat(regional(language), { dateStyle: 'medium', timeStyle: 'short' }).format(date)
  return `${writtenDate(today(date))}, ${new Intl.DateTimeFormat('fr-CH', { hour: '2-digit', minute: '2-digit' }).format(date)}`
}

function History({ id, books }: { id: string; books: Books }) {
  const { t, i18n } = useTranslation()
  const { me, space } = useSession()
  const query = useQuery({
    queryKey: ['history', space.id, id],
    queryFn: async () => (await api.GET('/spaces/{space}/operations/{id}/history', { params: { path: { space: space.id, id } } })).data!.history,
  })
  const members = useQuery(membersQuery(space.id))
  const offline = useOffline()
  // The history gives names: two members of one name are not told apart, so neither is « vous ».
  const alone = members.data?.filter((m) => m.name === me.name).length === 1

  const money = (m: Amount) => (m.amount.startsWith('-') ? '−' : '+') + formatMoney({ ...m, amount: m.amount.replace('-', '') }, i18n.language)
  /** Each thing that may change, as words. */
  const words = (o: components['schemas']['Operation']) => ({
    account: books.accounts.get(o.account_id)?.name ?? t('notShared'),
    amount: money(o.amount),
    category: o.splits
      .filter((s) => s.kind === 'category')
      .map((s) => books.categories.get(s.category_id ?? '')?.name ?? t('noCategory'))
      .join(', '),
    date: writtenDate(dayOf(o)),
    valueDate: o.value_on ? writtenDate(o.value_on) : '',
    payee: o.payee ?? '',
    note: o.note ?? '',
  })

  function sentence(e: Entry) {
    const who = !e.author ? t('somebody') : e.former ? t('formerMember', { name: e.author }) : e.author
    const created = e.action === 'create' && e.after ? words(e.after) : undefined
    const what = created && [created.amount, created.category].filter(Boolean).join(', ')
    let changed: string[] = []
    let before = ''
    if (e.action === 'update' && e.before && e.after) {
      const [was, is] = [words(e.before), words(e.after)]
      const keys = (Object.keys(was) as (keyof typeof was)[]).filter((k) => was[k] !== is[k])
      changed = keys.map((k) => t(`changed_${k}`))
      before = keys.map((k) => `${t(`changed_${k}`)} ${was[k] || t('nothing')}`).join(', ')
    }
    const key = e.action === 'update' && !changed.length ? 'history_changed' : `history_${e.action}`
    return (
      <>
        <p>{t(alone && !e.former && e.author === me.name ? `${key}_you` : key, { who, what, fields: changed.join(', ') })}</p>
        {before && <p className="hint">{t('before', { values: before })}</p>}
      </>
    )
  }

  return (
    <>
      <h2>{t('history')}</h2>
      {offline && !query.data ? (
        <p className="hint">{t('needsNetwork')}</p>
      ) : !query.data ? (
        <Pending queries={[query]} />
      ) : (
        <ul className="card list history">
          {query.data.map((e, i) => (
            <li key={i}>
              <time className="hint" dateTime={e.at}>
                {moment(e.at, i18n.language)}
              </time>
              {sentence(e)}
            </li>
          ))}
        </ul>
      )}
    </>
  )
}
