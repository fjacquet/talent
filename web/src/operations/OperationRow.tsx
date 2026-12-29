// One operation on two lines, as in the mockup: who and how much, then what and where.
import { ArrowLeftRight, Lock } from 'lucide-react'
import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import type { Account, Category } from '../api/queries'
import type { Operation } from '../api/client'
import { dateText, shiftDate } from '../lib/dateInput'
import { Disc } from '../ui/Disc'
import { logoUrl } from '../ui/LogoPicker'
import { Money } from '../ui/Money'
import { formatMoney } from '../money/money'

type Props = {
  operation: Operation
  /** By id. */
  accounts: Map<string, Pick<Account, 'name'>>
  categories: Map<string, Pick<Category, 'name' | 'icon' | 'color'>>
  space: string
  /** While several are chosen: a box in place of the way to the operation. */
  pick?: { ticked: (id: string) => boolean; offered: (o: Operation) => boolean; onTick: (o: Operation, ticked: boolean) => void }
  /** Its place in the whole list, from 1: only a part of a long one is in the page. */
  position?: number
  total?: number
}

/** What names an operation: the payee, else the transfer, else the category. */
export function operationTitle(o: Operation, accounts: Props['accounts'], categories: Props['categories'], t: TFunction): string {
  const { transfer } = o
  if (o.payee) return o.payee
  if (o.trade) return `${t(`trade_${o.trade.kind}`)} · ${o.trade.name}`
  if (!transfer) {
    if (o.splits.every((s) => s.kind === 'adjustment')) return t('adjustment')
    const first = o.splits.find((s) => s.kind === 'category' && s.category_id)
    return (first && categories.get(first.category_id!)?.name) ?? t('noCategory')
  }
  const out = o.amount.amount.startsWith('-')
  const other = accounts.get(transfer.counterpart)?.name
  const arrived = transfer.counterpart_amount
  const way = arrived && arrived.currency !== o.amount.currency ? 'exchange' : 'transfer'
  return other ? t(`${way}${out ? 'To' : 'From'}`, { account: other }) : t(out ? 'transferSent' : 'transferReceived')
}

export function OperationRow({ operation: o, accounts, categories, space, pick, position, total }: Props) {
  const { t, i18n } = useTranslation()
  const { transfer, state } = o
  const out = o.amount.amount.startsWith('-')
  const lines = transfer ? [] : o.splits.filter((s) => s.kind === 'category')
  const first = lines.find((s) => s.category_id)
  const category = first && categories.get(first.category_id!)
  const others = new Set(lines.map((s) => s.category_id ?? '')).size - 1
  const what = category?.name ?? (transfer || lines.length === 0 ? undefined : t('noCategory'))

  const arrived = transfer?.counterpart_amount
  const exchange = !!arrived && arrived.currency !== o.amount.currency
  const title = operationTitle(o, accounts, categories, t)
  // Under a category filter: what of the whole counts in the total.
  const part = o.matching_amount && o.matching_amount.amount !== o.amount.amount ? o.matching_amount : undefined

  const sub = [
    transfer && t('transfer'),
    // Said once: without a payee the category already names the line.
    !transfer && (o.payee || others > 0) && (others > 0 ? t('andOthers', { category: what, count: others }) : what),
    lines.some((s) => s.refund) && t('refund'),
    part && t('ofWhich', { amount: formatMoney(part, i18n.language).replace('-', '−') }),
    accounts.get(o.account_id)?.name,
    transfer?.counterpart === 'not_shared' && t('notShared'),
    transfer?.counterpart === 'awaited' && t('awaited'),
    exchange && t(out ? 'arrived' : 'left', { amount: (out ? '+' : '−') + formatMoney({ ...arrived, amount: arrived.amount.replace('-', '') }, i18n.language) }),
    o.status === 'cleared' && t('isCleared'),
    o.status === 'locked' && t('status_locked'),
    state === 'planned' && t('planned'),
    state === 'cancelled' && t('cancelled'),
  ]

  const amount = <Money value={o.amount.amount} currency={o.amount.currency} signed />
  const text = (
    <>
      <span className="who">{title}</span>
      <span className={state === 'planned' ? 'amount planned' : 'amount'}>{state === 'cancelled' ? <s>{amount}</s> : amount}</span>
      <span className="sub">
        {o.status === 'locked' && <Lock aria-hidden="true" className="locked-mark" />}
        {sub.filter(Boolean).join(' · ')}
      </span>
    </>
  )
  return (
    <li className={['op', state, transfer && 'transfer'].filter(Boolean).join(' ')} aria-posinset={position} aria-setsize={total}>
      {pick ? (
        <label>
          <input type="checkbox" checked={pick.ticked(o.id)} disabled={!pick.offered(o)} onChange={(event) => pick.onTick(o, event.target.checked)} />
          {text}
        </label>
      ) : (
        <Link to={`/operations/${o.id}`} state={{ fromList: true }} data-id={o.id}>
          {transfer ? (
            <span className="disc disc-slate" aria-hidden="true">
              <ArrowLeftRight />
            </span>
          ) : (
            <Disc name={title} logo={logoUrl(space, o.logo)} icon={category?.icon ?? (o.payee ? undefined : 'tag')} color={category?.color} />
          )}
          {text}
        </Link>
      )}
    </li>
  )
}

export const dayOf = (o: Operation) => (o.operated_on ?? o.booked_on)!

type DaysProps = Omit<Props, 'operation' | 'position'> & {
  operations: Operation[]
  today: string
  level?: 'h2' | 'h3' | 'h4'
  /** How many come before these in the whole list. */
  before?: number
  /** The first day goes on from above, the last one goes on below: their card is one. */
  continued?: boolean
  continues?: boolean
}

/** Operations, newest first, under the day of each. */
export function OperationDays({ operations, today, level: Heading = 'h3', before = 0, continued, continues, ...rest }: DaysProps) {
  const { t, i18n } = useTranslation()
  const days = [...Map.groupBy(operations, dayOf)]
  const heading = (date: string) => {
    if (date === today) return t('today')
    const year = date.slice(0, 4) === today.slice(0, 4) ? undefined : ('numeric' as const)
    const words = dateText(date, i18n.language, { weekday: 'long', day: 'numeric', month: 'long', year })
    if (date > today) return t('upcoming', { date: words })
    return date === shiftDate(today, -1) ? t('yesterday', { date: words }) : words.charAt(0).toLocaleUpperCase() + words.slice(1)
  }
  let position = before
  return days.map(([date, list], i) => {
    const joined = [i === 0 && continued && 'continued', i === days.length - 1 && continues && 'continues']
    return (
      <section key={date}>
        {!(i === 0 && continued) && <Heading className="day">{heading(date)}</Heading>}
        <ul className={['card ops', ...joined].filter(Boolean).join(' ')}>
          {list.map((o) => (
            <OperationRow key={o.id} operation={o} position={++position} {...rest} />
          ))}
        </ul>
      </section>
    )
  })
}
