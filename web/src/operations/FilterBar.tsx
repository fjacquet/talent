// The filters of the list: chosen in a dialog, each shown as a chip that removes it. All live in the address.
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Check, SlidersHorizontal, X } from 'lucide-react'
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import type { useBooks } from '../api/queries'
import { useSession } from '../auth/session'
import { short } from '../i18n'
import { shiftMonth, today } from '../lib/dateInput'
import { useOffline } from '../offline/Offline'
import { projectsQuery } from '../projects/queries'
import { aliasesQuery } from '../settings/payeeAlias'
import { periodOf } from '../reports/period'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { tree } from './CategoryPicker'
import { writtenDate } from './fields'
import { optionText } from './CategoryOptions'
import { DateRange } from '../ui/DateRange'
import { useWide } from '../ui/useWide'

export const names = ['q', 'account', 'among', 'project', 'category', 'payee', 'alias', 'side', 'currency', 'state', 'only', 'from', 'to', 'budget'] as const
// And what only goes with one of them: 'subcategories' widens the category, 'line' and 'date' say what of the budget.
export const companions = ['subcategories', 'line', 'date'] as const
export type Filtering = Record<(typeof names)[number] | (typeof companions)[number], string>
type Books = NonNullable<ReturnType<typeof useBooks>['books']>
type Set = (values: Partial<Filtering>) => void

// French puts a space inside its quotation marks, the German and Italian of Switzerland none.
const quoted = { fr: (q: string) => `« ${q} »`, en: (q: string) => `“${q}”`, de: (q: string) => `«${q}»`, it: (q: string) => `«${q}»` }

export function FilterBar({ filters, set, books, fixedAccount, payee }: {
  filters: Filtering
  set: Set
  books: Books
  fixedAccount: boolean
  /** The name behind the payee filter, as the operations found carry it. */
  payee?: string
}) {
  const { t, i18n } = useTranslation()
  const [open, setOpen] = useState(false)
  const { space } = useSession()
  const offline = useOffline()
  const projects = useQuery({ ...projectsQuery(space.id), enabled: !offline }).data ?? []
  const aliases = useQuery({ ...aliasesQuery(space.id), enabled: !offline && !!filters.alias }).data?.aliases ?? []
  // Kept for when the filters together find nothing.
  const [picked, setPicked] = useState<{ id: string; name: string }>()
  const payeeName = payee ?? (picked?.id === filters.payee ? picked?.name : undefined)
  const states = { planned: t('statePlanned'), posted: t('statePosted'), cancelled: t('stateCancelled') }
  const said: Record<(typeof names)[number], () => string> = {
    q: () => quoted[short(i18n.language)](filters.q),
    account: () => books.accounts.get(filters.account)?.name ?? '?',
    among: () => t('chosenAccounts', { count: filters.among.split(',').filter((id) => books.accounts.has(id)).length }),
    project: () => projects.find((p) => p.id === filters.project)?.name ?? t('project'),
    category: () => {
      if (filters.category === 'none') return t('noCategory')
      const name = books.categories.get(filters.category)?.name ?? '?'
      return filters.subcategories ? t('withSubcategories', { category: name }) : name
    },
    payee: () => (filters.payee === 'none' ? t('noPayee') : (payeeName ?? t('payee'))),
    alias: () => aliases.find((a) => a.id === filters.alias)?.name ?? t('payeeAlias'),
    side: () => t(filters.side === 'received' ? 'receivedSide' : 'spent'),
    currency: () => filters.currency,
    state: () => states[filters.state as keyof typeof states] ?? filters.state,
    only: () => t(filters.only === 'awaiting' ? 'onlyAwaiting' : filters.only === 'unmatched' ? 'onlyUnmatched' : 'onlyUncategorised'),
    budget: () => t('budgetLineFilter'),
    from: () => t('fromDay', { date: writtenDate(filters.from) }),
    to: () => t('toDay', { date: writtenDate(filters.to) }),
  }
  const used = names.filter((n) => filters[n] && !(n === 'account' && fixedAccount))
  const id = useId()
  // Open beside the list where the whole page is its own and has the room.
  const side = useWide('(min-width: 1400px)') && !fixedAccount
  // The label apart from the list: around it, its name would take in every option.
  const choice = (name: 'account' | 'project' | 'category' | 'state', label: string, options: (readonly [string, string])[]) => (
    <div className="field">
      <label htmlFor={`${id}${name}`}>{label}</label>
      <select
        id={`${id}${name}`}
        value={filters[name]}
        onChange={(event) => {
          const value = event.target.value
          // A category is taken with those under it.
          const mother = name === 'category' && [...books.categories.values()].some((c) => c.parent_id === value)
          set({ [name]: value, ...(name === 'category' && { subcategories: mother ? 'true' : '' }) })
        }}
      >
        <option value="">{t('all')}</option>
        {options.map(([value, text]) => (
          <option key={value} value={value}>
            {text}
          </option>
        ))}
      </select>
    </div>
  )
  const now = today()
  const periods = [
    ['thisMonth', periodOf('month', now)],
    ['lastMonth', periodOf('month', shiftMonth(now, -1))],
    ['thisYear', periodOf('year', now)],
  ] as const
  const fields = (
    <div className="filters">
      {!fixedAccount && choice('account', t('account'), [...books.accounts.values()].map((a) => [a.id, a.name]))}
      {choice('category', t('category'), [
        ['none', t('noCategory')],
        ...tree([...books.categories.values()]).map((c) => [c.id, optionText(c)] as const),
      ])}
      {projects.length > 0 && choice('project', t('project'), projects.map((p) => [p.id, p.name]))}
      <PayeeChoice
        value={filters.payee}
        name={payeeName}
        onPick={(payee, name) => {
          setPicked({ id: payee, name })
          set({ payee })
        }}
      />
      {choice('state', t('state'), Object.entries(states))}
      <div className="periods" role="group" aria-label={t('period')}>
        {periods.map(([name, range]) => {
          const on = filters.from === range.from && filters.to === range.to
          return (
            <button key={name} type="button" className="button chip" aria-pressed={on} onClick={() => set(on ? { from: '', to: '' } : range)}>
              {on && <Check aria-hidden="true" />}
              {t(name)}
            </button>
          )
        })}
      </div>
      <DateRange from={filters.from} to={filters.to} set={set} />
    </div>
  )
  return (
    <>
      {side ? (
        <aside className="card filters-side" aria-label={t('filters')}>
          {fields}
        </aside>
      ) : (
        <>
          <Button className="open-filters" onPress={() => setOpen(true)}>
            <SlidersHorizontal aria-hidden="true" />
            {t('filters')}
          </Button>
          {open && (
            <Dialog title={t('filters')} onClose={() => setOpen(false)}>
              {fields}
              <Button variant="primary" onPress={() => setOpen(false)}>
                {t('done')}
              </Button>
            </Dialog>
          )}
        </>
      )}
      {used.length > 0 && (
        <ul className="chips" aria-label={t('filtersInUse')}>
          {used.map((n) => (
            <li key={n}>
              <Button
                className="chip"
                aria-label={t('removeFilter', { filter: said[n]() })}
                onPress={() => set({ [n]: '', ...(n === 'category' && { subcategories: '' }), ...(n === 'budget' && { line: '', date: '' }) })}
              >
                {said[n]()}
                <X aria-hidden="true" />
              </Button>
            </li>
          ))}
        </ul>
      )}
    </>
  )
}

/** The payee is found by the start of its name, as when an operation is entered. */
function PayeeChoice({ value, name, onPick }: { value: string; name?: string; onPick: (id: string, name: string) => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const [text, setText] = useState('')
  const prefix = text.trim()
  const { data } = useQuery({
    queryKey: ['payees', space.id, prefix],
    queryFn: async () => (await api.GET('/spaces/{space}/payees', { params: { path: { space: space.id }, query: { prefix } } })).data!,
    enabled: !!prefix,
    placeholderData: keepPreviousData,
  })
  const id = useId()
  const chosen = value === 'none' ? t('noPayee') : (name ?? (value ? t('payee') : ''))
  // Nothing typed: the most used are often texts of a bank. The one chosen stays, to be taken off.
  const offered = prefix
    ? (data?.payees ?? []).slice(0, 5)
    : [{ id: 'none', name: t('noPayee') }, ...(value && value !== 'none' ? [{ id: value, name: chosen }] : [])]
  return (
    <div className="field payee-choice">
      <label htmlFor={id}>{t('payee')}</label>
      <input id={id} value={text} placeholder={chosen} maxLength={100} autoComplete="off" onChange={(event) => setText(event.target.value)} />
      <div className="suggestions" role="group" aria-label={t('knownPayees')}>
        {offered.map((p) => (
          <button
            key={p.id}
            type="button"
            className="button chip"
            aria-pressed={p.id === value}
            onClick={() => {
              setText('')
              onPick(p.id === value ? '' : p.id, p.name)
            }}
          >
            {p.id === value && <Check aria-hidden="true" />}
            <span>{p.name}</span>
          </button>
        ))}
      </div>
    </div>
  )
}
