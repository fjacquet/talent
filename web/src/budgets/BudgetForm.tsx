// A new budget, and the changes its owner makes: lines, amounts, accounts, sharing.
import { BackLink } from '../ui/BackLink'
import { useQuery } from '@tanstack/react-query'
import type { TFunction } from 'i18next'
import { ChevronLeft, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate, useNavigate, useParams } from 'react-router'
import { amountError } from '../accounts/fields'
import { api } from '../api/client'
import { membersQuery, useBooks, useRefresh, type Account, type Category } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { inCurrency, parseBalanceInput } from '../lib/amountInput'
import { monthOf, today } from '../lib/dateInput'
import { D } from '../money/money'
import { tree } from '../operations/CategoryPicker'
import { typed } from '../operations/fields'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Confirm } from '../ui/Confirm'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { Pending } from '../ui/Pending'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { useFollowing } from '../ui/useFollowing'
import { lineName } from './lineName'
import { budgetsQuery, type Budget, type BudgetLine } from './queries'
import { CategoryOptions } from '../operations/CategoryOptions'

type LineInput = components['schemas']['LineInput']
type Money = components['schemas']['Money']

/** An amount of a budget: zero or more. */
export function budgetAmount(text: string, currency: string) {
  const parsed = parseBalanceInput(text, currency)
  if ('error' in parsed) return parsed
  return new D(parsed.amount.amount).isNegative() ? ({ error: 'minus' } as const) : parsed
}

/** Why an amount of a budget cannot be read, or nothing. */
export function amountProblem(t: TFunction, text: string, currency: string) {
  const parsed = budgetAmount(text, currency)
  if (!('error' in parsed)) return undefined
  return parsed.error === 'minus' ? t('amountSign') : amountError(t, parsed.error, text, currency)
}

function AmountField({ label, hint, value, currency, onChange }: { label: string; hint?: string; value: string; currency: string; onChange: (value: string) => void }) {
  const { t } = useTranslation()
  return (
    <Field
      label={label}
      hint={hint}
      value={value}
      onChange={onChange}
      isRequired
      validate={(text) => amountProblem(t, text, currency) ?? true}
      inputProps={{ inputMode: 'decimal', autoComplete: 'off' }}
    />
  )
}

const periods = [
  ['monthly', 1, 'month'],
  ['weekly', 1, 'week'],
  ['quarterly', 3, 'month'],
  ['halfYearly', 6, 'month'],
  ['yearly', 1, 'year'],
] as const

type Draft = { category: string; side: 'spent' | 'received'; amount: string; period: string; starts: string; ends: string; carry: boolean; from?: 'proposal' | 'hand'; was?: string }

const emptyLine = (): Draft => ({ category: '', side: 'spent', amount: '', period: 'monthly', starts: monthOf(today()).from, ends: '', carry: false })

/** The lines but those that a proposal made and nobody changed: its figures hold for its accounts alone. */
function unproposed(lines: Draft[]): Draft[] {
  const kept = lines.filter((line) => line.from !== 'proposal')
  return kept.length ? kept : [emptyLine()]
}

/** The lines changed by hand stay, and the proposal gives the others. */
function withProposal(lines: Draft[], proposed: Draft[]): Draft[] {
  const mine = lines.filter((line) => line.from === 'hand')
  return [...mine, ...proposed.filter((p) => !mine.some((line) => line.category === p.category && line.side === p.side))]
}

function input(line: Draft, amount: Money): LineInput {
  const [, every, unit] = periods.find((p) => p[0] === line.period)!
  return {
    category_id: line.category || null,
    side: line.side,
    amount,
    every,
    unit,
    starts_on: line.starts,
    ends_on: line.ends || null,
    carry: line.carry,
  }
}

function LineFields({ line, change, currency, categories }: { line: Draft; change: (part: Partial<Draft>) => void; currency: string; categories: Category[] }) {
  const { t } = useTranslation()
  const sense = categories.find((c) => c.id === line.category)?.sense
  return (
    <>
      <label className="field">
        <span>{t('category')}</span>
        <select
          value={line.category}
          onChange={(event) => {
            const chosen = categories.find((c) => c.id === event.target.value)
            // A category of one sense has one side.
            change({ category: event.target.value, ...(chosen && chosen.sense !== 'both' && { side: chosen.sense === 'income' ? 'received' : 'spent' }) })
          }}
        >
          <option value="">{t('otherCategories')}</option>
          <CategoryOptions categories={tree(categories)} />
        </select>
      </label>
      {(!sense || sense === 'both') && (
        <label className="field">
          <span>{t('side')}</span>
          <select value={line.side} onChange={(event) => change({ side: event.target.value as Draft['side'] })}>
            <option value="spent">{t('spent')}</option>
            <option value="received">{t('receivedSide')}</option>
          </select>
        </label>
      )}
      <AmountField
        label={t('amount')}
        hint={line.was && t('wasAmount', { amount: line.was })}
        value={line.amount}
        currency={currency}
        onChange={(amount) => change({ amount })}
      />
      <label className="field">
        <span>{t('period')}</span>
        <select value={line.period} onChange={(event) => change({ period: event.target.value })}>
          {periods.map(([name]) => (
            <option key={name} value={name}>
              {t(name)}
            </option>
          ))}
        </select>
      </label>
      <details className="more">
        <summary>{t('moreDetails')}</summary>
        <div className="card">
          <label className="check">
            <input type="checkbox" checked={line.carry} onChange={(event) => change({ carry: event.target.checked })} />
            {t('carryOver')}
          </label>
          <Field label={t('startsOn')} value={line.starts} onChange={(starts) => change({ starts })} isRequired inputProps={{ type: 'date' }} />
          <Field label={t('endsOn')} hint={t('optional')} value={line.ends} onChange={(ends) => change({ ends })} inputProps={{ type: 'date' }} />
        </div>
      </details>
    </>
  )
}

function AccountChoice({ accounts, chosen, disabled, onChange }: { accounts: Account[]; chosen: string[]; disabled?: boolean; onChange: (ids: string[]) => void }) {
  const { t } = useTranslation()
  return (
    <fieldset className="ticks" disabled={disabled}>
      <legend>{t('budgetAccounts')}</legend>
      {accounts.map((a) => (
        <label key={a.id} className="check">
          <input
            type="checkbox"
            checked={chosen.includes(a.id)}
            onChange={(event) => onChange(event.target.checked ? [...chosen, a.id] : chosen.filter((id) => id !== a.id))}
          />
          {a.name}
        </label>
      ))}
    </fieldset>
  )
}

const readable = (accounts: Account[]) => accounts.filter((a) => a.level !== 'balance')

export function BudgetScreen() {
  const { t } = useTranslation()
  const { space } = useSession()
  const { id } = useParams()
  const { books, queries } = useBooks(space.id)
  const budgets = useQuery({ ...budgetsQuery(space.id, today()), enabled: !!id })
  const budget = budgets.data?.find((b) => b.id === id)
  const title = id ? (budget?.name ?? t('budget')) : t('newBudget')
  if (!books || (id && !budgets.data)) {
    return (
      <Page title={title}>
        <Pending queries={[...queries, budgets]} />
      </Page>
    )
  }
  if (id && !budget?.mine) return <Navigate to="/budgets" replace />
  const accounts = readable([...books.accounts.values()])
  const categories = [...books.categories.values()]
  return (
    <Page title={title}>
      <BackLink>
        <Link to="/budgets" className="back">
          <ChevronLeft aria-hidden="true" />
          {t('budgets')}
        </Link>
      </BackLink>
      {budget ? (
        <Change key={budget.id} budget={budget} accounts={accounts} categories={categories} />
      ) : (
        <New accounts={accounts.filter((a) => !a.closed)} categories={categories} />
      )}
    </Page>
  )
}

function New({ accounts, categories }: { accounts: Account[]; categories: Category[] }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const navigate = useNavigate()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const currencies = [...new Set(accounts.map((a) => a.currency))]
  const [name, setName] = useState('')
  const [chosenCurrency, setCurrency] = useState<string>()
  const currency = chosenCurrency ?? currencies[0] ?? 'CHF'
  const of = accounts.filter((a) => a.currency === currency)
  const [picked, setPicked] = useState<string[]>()
  // All of the currency at first: what a family budget most often takes.
  const chosen = picked ?? of.map((a) => a.id)
  const [lines, setLines] = useState<Draft[]>([emptyLine()])
  const [said, setSaid] = useState('')

  async function propose() {
    const { data } = await api.GET('/spaces/{space}/budgets/proposal', {
      params: { path: { space: space.id }, query: { currency, account: chosen } },
    })
    if (!data!.lines.length) return setSaid(t('proposalTooEarly'))
    const proposed = data!.lines.map(
      (l): Draft => ({ ...emptyLine(), category: l.category_id ?? '', amount: typed(l.amount.amount, i18n.language), from: 'proposal' }),
    )
    // As they are by now: a line may have been typed while the answer came.
    setLines((now) => withProposal(now, proposed))
    setSaid(t('proposalFrom', { count: data!.months }))
  }

  async function create() {
    const read = lines.flatMap((line) => {
      const parsed = budgetAmount(line.amount, currency)
      return 'error' in parsed ? [] : [input(line, parsed.amount)]
    })
    if (read.length !== lines.length) return // the fields say why
    await api.POST('/spaces/{space}/budgets', { params: { path: { space: space.id } }, body: { name, currency, account_ids: chosen, lines: read } })
    await refresh()
    navigate('/budgets')
  }

  if (!accounts.length) return <p className="card">{t('noBudgetAccount')}</p>
  return (
    <form
      className="whole"
      onSubmit={(event) => {
        event.preventDefault()
        void run(create)
      }}
    >
      <div className="columns wide">
        <div className="stack">
          <Card>
            <Field label={t('name')} value={name} onChange={setName} isRequired maxLength={100} autoComplete="off" />
            {currencies.length > 1 && (
              <label className="field">
                <span>{t('currency')}</span>
                <select
                  value={currency}
                  disabled={busy}
                  onChange={(event) => {
                    const next = event.target.value
                    setCurrency(next)
                    setPicked(undefined)
                    setLines(unproposed(lines).map((line) => inCurrency(line, currency, next)))
                    setSaid('')
                  }}
                >
                  {currencies.map((c) => (
                    <option key={c}>{c}</option>
                  ))}
                </select>
              </label>
            )}
            <AccountChoice
              accounts={of}
              chosen={chosen}
              disabled={busy}
              onChange={(ids) => {
                setPicked(ids)
                setLines(unproposed(lines))
                setSaid('')
              }}
            />
          </Card>
        </div>
        <div className="stack">
          <h2>{t('budgetLines')}</h2>
          <Button isDisabled={busy || !chosen.length} onPress={() => void run(propose)}>
            {t('propose')}
          </Button>
          <p role="status" className="hint">
            {said}
          </p>
          {lines.map((line, i) => (
            <Card key={i} role="group" aria-label={t('lineNumber', { n: i + 1 })}>
              <LineFields
                line={line}
                currency={currency}
                categories={categories}
                change={(part) => setLines(lines.map((l, n) => (n === i ? { ...l, ...part, from: 'hand' } : l)))}
              />
              {lines.length > 1 && (
                <Button variant="link" className="danger" aria-label={t('removeLine', { n: i + 1 })} onPress={() => setLines(lines.filter((_, n) => n !== i))}>
                  <Trash2 aria-hidden="true" />
                  {t('removeBudgetLine')}
                </Button>
              )}
            </Card>
          ))}
          <Button onPress={() => setLines([...lines, emptyLine()])}>{t('addLine')}</Button>
        </div>
      </div>
      <ErrorMessage error={error} />
      <Button variant="primary" type="submit" isPending={busy} isDisabled={!chosen.length}>
        {t('createBudget')}
      </Button>
    </form>
  )
}

function Change({ budget, accounts, categories }: { budget: Budget; accounts: Account[]; categories: Category[] }) {
  const { t } = useTranslation()
  const { me, space } = useSession()
  const navigate = useNavigate()
  const refresh = useRefresh()
  const toast = useToast()
  const members = useQuery(membersQuery(space.id))
  const { busy, error, run } = useAction()
  const { draft, before, change, saved } = useFollowing({ name: budget.name, accounts: budget.account_ids.join() })
  const shown = accounts.filter((a) => a.currency === budget.currency)
  // One that changed currency is not listed, and is let go of when the form is saved.
  const chosen = draft.accounts.split(',').filter((id) => shown.some((a) => a.id === id))
  const [adding, setAdding] = useState<Draft>()
  const [deleting, setDeleting] = useState(false)
  const path = { space: space.id, id: budget.id }
  const byId = new Map(categories.map((c) => [c.id, c]))
  const shares = new Map(budget.shares?.map((s) => [s.user_id, s]))
  const others = members.data?.filter((m) => m.id !== me.id) ?? []

  const done = async () => {
    await refresh()
    toast({ message: t('saved') })
  }

  async function add(line: Draft) {
    const parsed = budgetAmount(line.amount, budget.currency)
    if ('error' in parsed) return
    await api.POST('/spaces/{space}/budgets/{id}/lines', { params: { path }, body: input(line, parsed.amount) })
    setAdding(undefined)
    await done()
  }

  return (
    <>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          void run(async () => {
            // Only what changed here: the rest may have changed on another device.
            await api.PATCH('/spaces/{space}/budgets/{id}', {
              params: { path },
              body: { ...(draft.name !== before.name && { name: draft.name }), ...(chosen.join() !== before.accounts && { account_ids: chosen }) },
            })
            saved({ name: draft.name, accounts: chosen.join() })
            await done()
          })
        }}
      >
        <Card>
          <Field label={t('name')} value={draft.name} onChange={(name) => change({ name })} isRequired maxLength={100} autoComplete="off" />
          <AccountChoice accounts={shown} chosen={chosen} onChange={(ids) => change({ accounts: ids.join() })} />
          <Button type="submit" isPending={busy} isDisabled={!chosen.length}>
            {t('save')}
          </Button>
        </Card>
      </form>

      <h2>{t('budgetLines')}</h2>
      {budget.lines.map((line) => (
        <Line key={line.id} budget={budget} line={line} name={lineName(line, byId, t)} />
      ))}
      {adding ? (
        <form
          onSubmit={(event) => {
            event.preventDefault()
            void run(() => add(adding))
          }}
        >
          <Card role="group" aria-label={t('addLine')}>
            <LineFields line={adding} currency={budget.currency} categories={categories} change={(part) => setAdding({ ...adding, ...part })} />
            <Button variant="primary" type="submit" isPending={busy}>
              {t('addLine')}
            </Button>
          </Card>
        </form>
      ) : (
        <Button onPress={() => setAdding(emptyLine())}>{t('addLine')}</Button>
      )}

      {others.length > 0 && (
        <Card>
          <fieldset className="ticks">
            <legend>{t('sharedBudget')}</legend>
            <p className="hint">{t('sharedBudgetText')}</p>
            {others.map((m) => (
              <label key={m.id} className="check">
                <input
                  type="checkbox"
                  checked={shares.has(m.id)}
                  disabled={busy}
                  onChange={(event) =>
                    void run(async () => {
                      const user_ids = event.target.checked ? [...shares.keys(), m.id] : [...shares.keys()].filter((id) => id !== m.id)
                      await api.PUT('/spaces/{space}/budgets/{id}/shares', { params: { path }, body: { user_ids } })
                      await done()
                    })
                  }
                />
                <span>
                  {m.name}
                  {shares.get(m.id)?.has === false && <span className="hint">{t('shareWithoutRight')}</span>}
                </span>
              </label>
            ))}
          </fieldset>
        </Card>
      )}
      <ErrorMessage error={error} />
      <Button variant="link" className="danger" onPress={() => setDeleting(true)}>
        {t('deleteBudget')}
      </Button>
      {deleting && (
        <Confirm
          title={t('deleteBudget')}
          confirm={t('delete')}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await api.DELETE('/spaces/{space}/budgets/{id}', { params: { path } })
            navigate('/budgets')
            void refresh()
          }}
        >
          <p>{t('deleteBudgetText')}</p>
        </Confirm>
      )}
    </>
  )
}

function Line({ budget, line, name }: { budget: Budget; line: BudgetLine; name: string }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const toast = useToast()
  const { busy, error, run } = useAction()
  const { draft, before, change, saved } = useFollowing({
    amount: typed(line.amount.amount, i18n.language),
    carry: line.carry,
    ends: line.ends_on ?? '',
  })
  const { amount, carry, ends } = draft
  const [scope, setScope] = useState<'period' | 'from' | 'all'>('from')
  const path = { space: space.id, id: budget.id, line: line.id }
  // A new amount applies to periods, and an ended line has none left.
  const ended = !line.active && line.from <= today()

  async function save() {
    const parsed = budgetAmount(amount, budget.currency)
    if ('error' in parsed) return
    await api.PATCH('/spaces/{space}/budgets/{id}/lines/{line}', {
      params: { path },
      body: {
        // Only what changed here: the rest may have changed on another device.
        ...(amount !== before.amount && { amount: parsed.amount, scope, date: today() }),
        ...(carry !== before.carry && { carry }),
        ...(ends !== before.ends && { ends_on: ends || null }),
      },
    })
    saved(draft)
    await refresh()
    toast({ message: t('saved') })
  }

  return (
    <form
      onSubmit={(event) => {
        event.preventDefault()
        void run(save)
      }}
    >
      <Card role="group" aria-label={name}>
        <h3>{name}</h3>
        {ended ? (
          <p className="hint">{t('lineInactive')}</p>
        ) : (
          <AmountField label={t('amount')} value={amount} currency={budget.currency} onChange={(amount) => change({ amount })} />
        )}
        {amount !== before.amount && (
          <label className="field">
            <span>{t('changeScope')}</span>
            <select value={scope} onChange={(event) => setScope(event.target.value as typeof scope)}>
              <option value="period">{t('scopePeriod')}</option>
              <option value="from">{t('scopeFrom')}</option>
              <option value="all">{t('scopeAll')}</option>
            </select>
          </label>
        )}
        <details className="more">
          <summary>{t('moreDetails')}</summary>
          <div className="card">
            <label className="check">
              <input type="checkbox" checked={carry} onChange={(event) => change({ carry: event.target.checked })} />
              {t('carryOver')}
            </label>
            <Field label={t('endsOn')} hint={t('optional')} value={ends} onChange={(ends) => change({ ends })} inputProps={{ type: 'date' }} />
            <Button
              variant="link"
              className="danger"
              isDisabled={busy}
              onPress={() =>
                void run(async () => {
                  await api.DELETE('/spaces/{space}/budgets/{id}/lines/{line}', { params: { path } })
                  await refresh()
                })
              }
            >
              {t('removeBudgetLine')}
            </Button>
          </div>
        </details>
        <ErrorMessage error={error} />
        <Button type="submit" isPending={busy} aria-label={`${t('save')} : ${name}`}>
          {t('save')}
        </Button>
      </Card>
    </form>
  )
}
