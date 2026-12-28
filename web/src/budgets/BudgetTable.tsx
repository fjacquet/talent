// A budget on a computer: a table, the three periods before beside this one, and the amounts typed in it.
import { useQueries } from '@tanstack/react-query'
import { Plus, Trash2 } from 'lucide-react'
import { Fragment, useId, useRef, useState, type KeyboardEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api, ApiError } from '../api/client'
import { useRefresh, type Category } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { dateText, monthOf, shiftMonth } from '../lib/dateInput'
import { D } from '../money/money'
import { tree } from '../operations/CategoryPicker'
import { CategoryOptions } from '../operations/CategoryOptions'
import { typed, writtenDate } from '../operations/fields'
import { Button } from '../ui/Button'
import { Confirm } from '../ui/Confirm'
import { ErrorMessage } from '../ui/ErrorMessage'
import { errorText } from '../ui/errorText'
import { Field } from '../ui/Field'
import { Money } from '../ui/Money'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { amountProblem, budgetAmount } from './BudgetForm'
import { lineName } from './lineName'
import { otherDays, periodsBefore, rest, some } from './model'
import { budgetsQuery, type Budget, type BudgetLine } from './queries'

type Period = Pick<BudgetLine, 'from' | 'every' | 'unit'>

/** The month of the figures: that of the monthly lines, else the month shown. */
const monthly = (budget: Budget, date: string): Period => ({ from: budget.month?.from ?? monthOf(date).from, every: 1, unit: 'month' })

const inMonth = (budget: Budget, line: BudgetLine) => !!budget.month?.lines.includes(line.id)

/** A sum of the values there are; nothing without one. */
const sum = (values: (string | undefined)[]) => {
  const there = values.filter((v) => v !== undefined)
  return there.length ? there.reduce((total, v) => total.plus(v), new D(0)).toFixed() : undefined
}

export function BudgetTables({ budgets, date, categories }: { budgets: Budget[]; date: string; categories: Map<string, Category> }) {
  const { space } = useSession()
  // A line of another period than the month has its own periods before: theirs are asked for too.
  const periods = budgets.flatMap((b) => [monthly(b, date), ...b.lines.filter((l) => !inMonth(b, l))])
  const days = [...new Set(periods.flatMap(periodsBefore))].sort()
  const asked = useQueries({ queries: days.map((day) => budgetsQuery(space.id, day)) })
  const at = new Map(days.map((day, i) => [day, asked[i].data]))
  const failed = asked.find((q) => q.error && !q.data)?.error
  return (
    <>
      {failed && <ErrorMessage error={failed} />}
      {budgets.map((budget) => (
        <BudgetTable key={budget.id} budget={budget} date={date} categories={categories} at={at} />
      ))}
    </>
  )
}

function BudgetTable({ budget, date, categories, at }: {
  budget: Budget
  date: string
  categories: Map<string, Category>
  /** The budgets as they stood on the days before, those not yet answered absent. */
  at: Map<string, Budget[] | undefined>
}) {
  const { t, i18n } = useTranslation()
  const [adding, setAdding] = useState(false)
  const month = monthly(budget, date)
  const columns = periodsBefore(month)
  const main = budget.lines.filter((l) => inMonth(budget, l))
  const others = budget.lines.filter((l) => !inMonth(budget, l))
  const before = (day: string) => at.get(day)?.find((b) => b.id === budget.id)
  const short = (day: string) =>
    dateText(day, i18n.language, month.from.endsWith('-01') ? { month: 'short' } : { day: 'numeric', month: 'short' })
  const list = (line: string, day: string) => `/operations?${new URLSearchParams({ budget: budget.id, line, date: day })}`
  const bare = (value: string, className?: string) => (
    <span className={className}>
      <Money value={value} currency={budget.currency} bare />
    </span>
  )
  const opens = (value: string | undefined, line: string, day: string) =>
    value === undefined ? '—' : <Link to={list(line, day)}>{bare(value)}</Link>
  const title = `${budget.name} · ${dateText(monthOf(date).from, i18n.language, { month: 'long', year: 'numeric' })}`
  const days = otherDays(budget.month, monthOf(date))
  const width = columns.length + 6

  // The cell is the amount typed: what is carried stands beside it, and counts in what is left.
  const carried = (amount: string) => (
    <span className="hint">
      <Money value={amount} currency={budget.currency} signed bare /> {t('tableCarried')}
    </span>
  )
  const carriedTotal = sum(main.flatMap((l) => (l.carried ? [l.carried.amount] : [])))
  const total = carriedTotal === undefined ? undefined : { amount: carriedTotal, currency: budget.currency }
  const row = (line: BudgetLine) => {
    const name = lineName(line, categories, t)
    const own = inMonth(budget, line) ? columns : periodsBefore(line)
    const left = line.active && line.spent ? rest(line) : undefined
    // An ended line has no period left for a new amount to apply to.
    const open = budget.mine && (line.active || line.from > date)
    return (
      <tr key={line.id}>
        <th scope="row">
          {name}
          {!inMonth(budget, line) && <span className="hint">{`${writtenDate(line.from)} – ${writtenDate(line.to)}`}</span>}
        </th>
        {own.map((day) => {
          const past = before(day)?.lines.find((l) => l.id === line.id)
          return (
            <td key={day} className="past">
              {!at.get(day) ? '…' : opens(past?.active ? past.spent?.amount : undefined, line.id, day)}
              {/* The column says a month: another period says its own start. */}
              {past?.active && !inMonth(budget, line) && <span className="hint">{writtenDate(past.from)}</span>}
            </td>
          )
        })}
        <td>{opens(line.spent?.amount, line.id, date)}</td>
        <td>{some(line.planned) ? opens(line.planned!.amount, line.id, date) : '—'}</td>
        <td>
          {open ? <AmountCell key={`${line.id} ${date}`} budget={budget} line={line} name={name} date={date} /> : bare(line.amount.amount)}
          {some(line.carried) && carried(line.carried!.amount)}
        </td>
        {/* What is received is still to come while it is above zero: nothing is wrong below. */}
        <td>{left ? bare(left.toFixed(), left.lt(0) && line.side === 'spent' ? 'over' : undefined) : '—'}</td>
        <td>{budget.mine && <Remove budget={budget} line={line} name={name} />}</td>
      </tr>
    )
  }

  const outside = (b: Budget | undefined) => b?.outside?.amount
  return (
    <section className="budget" aria-label={budget.name}>
      <div className="section-head">
        <h2>{budget.name}</h2>
        {budget.mine && (
          <Link to={`/budgets/${budget.id}`} aria-label={`${t('change')} : ${budget.name}`}>
            {t('change')}
          </Link>
        )}
      </div>
      <div className="card budget-table">
        <table>
          <caption>
            {title} ({budget.currency}){days && ` · ${writtenDate(days.from)} – ${writtenDate(days.to)}`}
            <span className="hint">{t('tableRest')}</span>
          </caption>
          <thead>
            <tr>
              <th scope="col">{t('category')}</th>
              {columns.map((day, i) => (
                <th key={day} scope="col" className="past">
                  {/* The first day of each, a month apart. */}
                  {short(shiftMonth(month.from, i - columns.length))}
                </th>
              ))}
              <th scope="col">{t('columnSpent')}</th>
              <th scope="col">{t('columnPlanned')}</th>
              <th scope="col">{t('columnAmount')}</th>
              <th scope="col">{t('columnRest')}</th>
              <th scope="col">
                <span className="sr-only">{t('removeBudgetLine')}</span>
              </th>
            </tr>
          </thead>
          <tbody>{main.map(row)}</tbody>
          {budget.month && (
            <tbody className="total">
              <tr>
                <th scope="row">{t('tableTotal')}</th>
                {columns.map((day) => {
                  const lines = before(day)?.lines.filter((l) => l.active && budget.month!.lines.includes(l.id))
                  const total = sum(lines?.map((l) => l.spent?.amount) ?? [])
                  return (
                    <td key={day} className="past">
                      {total === undefined ? '—' : bare(total)}
                    </td>
                  )
                })}
                <td>{bare(budget.month.spent.amount)}</td>
                <td>{bare(budget.month.planned.amount)}</td>
                <td>
                  {bare(sum(main.map((l) => l.amount.amount))!)}
                  {some(total) && carried(total!.amount)}
                </td>
                <td>{bare(budget.month.left.amount, new D(budget.month.left.amount).lt(0) ? 'over' : undefined)}</td>
                <td />
              </tr>
            </tbody>
          )}
          {others.length > 0 && (
            <tbody>
              <tr>
                <th scope="colgroup" colSpan={width} className="group">
                  {t('tableOthers')}
                </th>
              </tr>
              {others.map(row)}
            </tbody>
          )}
          <tbody>
            <tr>
              <th scope="row">{t('outsideBudget')}</th>
              {columns.map((day) => (
                <td key={day} className="past">
                  {opens(outside(before(day)), 'none', day)}
                </td>
              ))}
              <td>{opens(outside(budget), 'none', date)}</td>
              <td>{some(budget.outside_planned) ? opens(budget.outside_planned!.amount, 'none', date) : '—'}</td>
              <td colSpan={3} />
            </tr>
          </tbody>
        </table>
      </div>
      {budget.mine &&
        (adding ? (
          <AddLine budget={budget} date={date} categories={categories} onDone={() => setAdding(false)} />
        ) : (
          <Button onPress={() => setAdding(true)}>
            <Plus aria-hidden="true" />
            {t('addLine')}
          </Button>
        ))}
    </section>
  )
}

const cells = 'input[data-cell]'

/** The amount of a line, typed in its cell and saved when the cell is left. */
function AmountCell({ budget, line, name, date }: { budget: Budget; line: BudgetLine; name: string; date: string }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const toast = useToast()
  const id = useId()
  // was: what the cell showed when the typing began, so that nothing changed meanwhile is written over.
  const [draft, setDraft] = useState<{ text: string; was: string }>()
  const [said, setSaid] = useState('')
  // One writing at a time for the line, each after the one before.
  const writing = useRef(Promise.resolve())
  const written = useRef<string>(undefined)
  const shown = typed(line.amount.amount, i18n.language)

  const amountOf = (text: string) => {
    const parsed = budgetAmount(text, budget.currency)
    return 'error' in parsed ? undefined : parsed.amount.amount
  }

  const path = { space: space.id, id: budget.id, line: line.id }
  const change = (body: components['schemas']['LinePatch']) =>
    api.PATCH('/spaces/{space}/budgets/{id}/lines/{line}', { params: { path }, body })

  /** Nothing was written: the line moved meanwhile, or the server said no. */
  async function refused(error: unknown) {
    written.current = undefined
    if (!(error instanceof ApiError && error.status === 409)) return setSaid(errorText(t, error))
    await refresh()
    setDraft(undefined)
    setSaid(t('cellChanged'))
  }

  async function write(amount: string, was: string) {
    const money = (value: string) => ({ amount: value, currency: budget.currency })
    let done
    try {
      done = (await change({ amount: money(amount), was: money(was), scope: 'from', date })).data!
    } catch (error) {
      return refused(error)
    }
    await refresh()
    // The figures on screen say it now. What was typed meanwhile starts from it.
    if (written.current === amount) written.current = undefined
    setDraft((now) => (now && amountOf(now.text) !== amount ? { ...now, was: amount } : undefined))
    toast({ message: t('saved'), action: { label: t('cancel'), run: () => queue(() => giveBack(done)) } })
  }

  /** Every amount as it was, those dated later that the change replaced included. */
  async function giveBack({ previous, amounts }: components['schemas']['LineAmounts']) {
    try {
      await change({ amounts: previous, replacing: amounts })
    } catch (error) {
      return refused(error)
    }
    await refresh()
    setDraft(undefined)
  }

  function queue(job: () => Promise<unknown>) {
    setSaid('')
    writing.current = writing.current.then(job).then(() => {})
  }

  function commit() {
    if (!draft) return
    const problem = amountProblem(t, draft.text, budget.currency)
    if (problem) return setSaid(problem)
    const amount = amountOf(draft.text)!
    const was = written.current ?? draft.was
    if (new D(amount).eq(was)) {
      // Already on its way, or as it was.
      if (written.current === undefined) setDraft(undefined)
      return
    }
    written.current = amount
    queue(() => write(amount, was))
  }

  function key(event: KeyboardEvent<HTMLInputElement>) {
    if (event.key === 'Escape') {
      setDraft(undefined)
      setSaid('')
      return
    }
    const step = event.key === 'ArrowUp' || (event.key === 'Enter' && event.shiftKey) ? -1 : event.key === 'ArrowDown' || event.key === 'Enter' ? 1 : 0
    if (!step) return
    event.preventDefault()
    const all = [...event.currentTarget.closest('table')!.querySelectorAll<HTMLInputElement>(cells)]
    const next = all[all.indexOf(event.currentTarget) + step]
    // Leaving the cell saves it; at either end there is nowhere to go, so it is saved where it is.
    if (next) next.focus()
    else commit()
  }

  const typedAmount = draft && amountOf(draft.text)
  const replaces = !!line.later?.length && typedAmount !== undefined && !new D(typedAmount).eq(draft!.was)
  const month = (from: string) =>
    dateText(from, i18n.language, { month: 'long', year: from.slice(0, 4) === date.slice(0, 4) ? undefined : 'numeric' })

  return (
    <>
      <input
        data-cell
        inputMode="decimal"
        autoComplete="off"
        aria-label={`${t('columnAmount')}, ${name}`}
        aria-invalid={!!draft && !!amountProblem(t, draft.text, budget.currency) && !!said}
        aria-describedby={[said && id, replaces && `${id}-later`].filter(Boolean).join(' ') || undefined}
        value={draft?.text ?? shown}
        onChange={(event) => {
          setSaid('')
          setDraft({ text: event.target.value, was: draft?.was ?? line.amount.amount })
        }}
        onFocus={(event) => event.target.select()}
        onBlur={commit}
        onKeyDown={key}
      />
      {/* Said before it is saved: the change also takes the place of what was dated later. */}
      {replaces && (
        <span id={`${id}-later`} className="cell-later">
          {t('cellReplaces')}{' '}
          {line.later!.map((later, i) => (
            <Fragment key={later.from}>
              {i > 0 && ', '}
              <Money value={later.amount.amount} currency={budget.currency} bare /> {t('cellFrom', { month: month(later.from) })}
            </Fragment>
          ))}
        </span>
      )}
      <span id={id} role="status" className="cell-said">
        {said}
      </span>
    </>
  )
}

function Remove({ budget, line, name }: { budget: Budget; line: BudgetLine; name: string }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const [asked, setAsked] = useState(false)
  return (
    <>
      <Button variant="link" className="danger" aria-label={`${t('removeBudgetLine')} : ${name}`} onPress={() => setAsked(true)}>
        <Trash2 aria-hidden="true" />
      </Button>
      {/* Its amounts, past ones included, do not come back: the one thing here that asks. */}
      {asked && (
        <Confirm
          title={`${t('removeBudgetLine')} : ${name}`}
          confirm={t('delete')}
          onClose={() => setAsked(false)}
          onConfirm={async () => {
            await api.DELETE('/spaces/{space}/budgets/{id}/lines/{line}', { params: { path: { space: space.id, id: budget.id, line: line.id } } })
            await refresh()
          }}
        >
          <p>{t('removeLineText')}</p>
        </Confirm>
      )}
    </>
  )
}

/** A monthly line from the period shown. Other periods, carrying over and ends are on the budget's own page. */
function AddLine({ budget, date, categories, onDone }: { budget: Budget; date: string; categories: Map<string, Category>; onDone: () => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const [category, setCategory] = useState('')
  const [amount, setAmount] = useState('')

  async function add() {
    const parsed = budgetAmount(amount, budget.currency)
    if ('error' in parsed) return
    await api.POST('/spaces/{space}/budgets/{id}/lines', {
      params: { path: { space: space.id, id: budget.id } },
      body: {
        category_id: category || null,
        side: categories.get(category)?.sense === 'income' ? 'received' : 'spent',
        amount: parsed.amount,
        every: 1,
        unit: 'month',
        starts_on: monthly(budget, date).from,
        ends_on: null,
        carry: false,
      },
    })
    await refresh()
    onDone()
  }

  return (
    <form
      className="card add-line"
      aria-label={t('addLine')}
      onSubmit={(event) => {
        event.preventDefault()
        void run(add)
      }}
      onKeyDown={(event) => event.key === 'Escape' && onDone()}
    >
      <label className="field">
        <span>{t('category')}</span>
        <select autoFocus value={category} onChange={(event) => setCategory(event.target.value)}>
          <option value="">{t('otherCategories')}</option>
          <CategoryOptions categories={tree([...categories.values()])} />
        </select>
      </label>
      <Field
        label={t('amount')}
        value={amount}
        onChange={setAmount}
        isRequired
        validate={(text) => amountProblem(t, text, budget.currency) ?? true}
        inputProps={{ inputMode: 'decimal', autoComplete: 'off' }}
      />
      <Button type="submit" variant="primary" isPending={busy}>
        {t('addLine')}
      </Button>
      <Button onPress={onDone}>{t('cancel')}</Button>
      <ErrorMessage error={error} />
    </form>
  )
}
