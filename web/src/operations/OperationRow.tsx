// One operation on two lines, as in the mockup: who and how much, then what and where.
import { ArrowLeftRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'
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
}

export function OperationRow({ operation: o, accounts, categories, space }: Props) {
  const { t, i18n } = useTranslation()
  const { transfer, state } = o
  const out = o.amount.amount.startsWith('-')
  const lines = transfer ? [] : o.splits.filter((s) => s.kind === 'category')
  const first = lines.find((s) => s.category_id)
  const category = first && categories.get(first.category_id!)
  const others = new Set(lines.map((s) => s.category_id ?? '')).size - 1
  const what = category?.name ?? (transfer ? undefined : t('noCategory'))

  const other = transfer && accounts.get(transfer.counterpart)?.name
  const arrived = transfer?.counterpart_amount
  const exchange = !!arrived && arrived.currency !== o.amount.currency
  const way = exchange ? 'exchange' : 'transfer'
  const transferTitle = other ? t(`${way}${out ? 'To' : 'From'}`, { account: other }) : t(out ? 'transferSent' : 'transferReceived')
  const title = o.payee ?? (transfer ? transferTitle : (what as string))

  const sub = [
    transfer && t('transfer'),
    // Said once: without a payee the category already names the line.
    !transfer && (o.payee || others > 0) && (others > 0 ? t('andOthers', { category: what, count: others }) : what),
    lines.some((s) => s.refund) && t('refund'),
    accounts.get(o.account_id)?.name,
    transfer?.counterpart === 'not_shared' && t('notShared'),
    transfer?.counterpart === 'awaited' && t('awaited'),
    exchange && t(out ? 'arrived' : 'left', { amount: (out ? '+' : '−') + formatMoney({ ...arrived, amount: arrived.amount.replace('-', '') }, i18n.language) }),
    (o.status === 'cleared' || o.status === 'locked') && t('isCleared'),
    state === 'planned' && t('planned'),
    state === 'cancelled' && t('cancelled'),
  ]

  const amount = <Money value={o.amount.amount} currency={o.amount.currency} signed />
  return (
    <li className={['op', state, transfer && 'transfer'].filter(Boolean).join(' ')}>
      {transfer ? (
        <span className="disc disc-slate" aria-hidden="true">
          <ArrowLeftRight />
        </span>
      ) : (
        <Disc name={title} logo={logoUrl(space, o.logo)} icon={category?.icon ?? (o.payee ? undefined : 'tag')} color={category?.color} />
      )}
      <span className="who">{title}</span>
      <span className={state === 'planned' ? 'amount planned' : 'amount'}>{state === 'cancelled' ? <s>{amount}</s> : amount}</span>
      <span className="sub">{sub.filter(Boolean).join(' · ')}</span>
    </li>
  )
}

/** Operations, newest first, under the day of each. */
export function OperationDays({ operations, today, ...rest }: { operations: Operation[]; today: string } & Omit<Props, 'operation'>) {
  const { t, i18n } = useTranslation()
  const days = Map.groupBy(operations, (o) => (o.operated_on ?? o.booked_on)!)
  const heading = (date: string) => {
    if (date === today) return t('today')
    const year = date.slice(0, 4) === today.slice(0, 4) ? undefined : ('numeric' as const)
    const words = dateText(date, i18n.language, { weekday: 'long', day: 'numeric', month: 'long', year })
    return date === shiftDate(today, -1) ? t('yesterday', { date: words }) : words.charAt(0).toLocaleUpperCase() + words.slice(1)
  }
  return [...days].map(([date, list]) => (
    <section key={date}>
      <h3 className="day">{heading(date)}</h3>
      <ul className="card ops">
        {list.map((o) => (
          <OperationRow key={o.id} operation={o} {...rest} />
        ))}
      </ul>
    </section>
  ))
}
