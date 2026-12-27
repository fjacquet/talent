// All operations, or those of one account: by day, searched and filtered, however long the list is.
import { keepPreviousData, useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Search, SlidersHorizontal, Undo2, X } from 'lucide-react'
import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type ReactNode, type RefObject } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useLocation, useNavigate, useNavigationType, useSearchParams } from 'react-router'
import { api, type Operation } from '../api/client'
import { useBooks, useRefresh, type Account } from '../api/queries'
import { useSession } from '../auth/session'
import { today } from '../lib/dateInput'
import { useKeys } from '../lib/shortcuts'
import { ImportLink, useOffline, Waiting } from '../offline/Offline'
import { copyOf } from '../offline/copy'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { ErrorMessage } from '../ui/ErrorMessage'
import { errorText } from '../ui/errorText'
import { Money } from '../ui/Money'
import { useToast } from '../ui/Toast'
import { canEdit, transition } from './actions'
import { tree } from './CategoryPicker'
import { writtenDate } from './fields'
import { dayOf, OperationDays } from './OperationRow'
import { useUndo } from './UndoDialog'

export function OperationsScreen() {
  const { t } = useTranslation()
  return (
    <Page title={t('allOperationsTitle')}>
      <ImportLink className="button plain import-link" />
      <Operations />
    </Page>
  )
}

/** Rows rendered together: with the margin below, fewer than 200 are ever in the page. */
export const chunkSize = 40

/** Where a list was left for one of its operations, so that coming back finds the same place. */
type Place = { y: number; row: string; chunk: number; heights: Map<number, number> }
const places = new Map<string, Place>()

const names = ['q', 'account', 'category', 'payee', 'side', 'currency', 'state', 'only', 'from', 'to'] as const
// And 'subcategories', which only widens the category.
type Filtering = Record<(typeof names)[number] | 'subcategories', string>
type Books = NonNullable<ReturnType<typeof useBooks>['books']>

export function Operations({ account }: { account?: Account }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const navigate = useNavigate()
  const location = useLocation()
  const [params, setParams] = useSearchParams()
  const { books, queries } = useBooks(space.id)
  const refresh = useRefresh()
  const toast = useToast()
  const undo = useUndo()
  const searchField = useRef<HTMLInputElement>(null)
  const { me } = useSession()
  const offline = useOffline()
  const kept = useQuery({ queryKey: ['kept', me.id, space.id], queryFn: async () => (await copyOf(me.id, space.id)) ?? null, enabled: offline })

  const filters = Object.fromEntries(
    [...names, 'subcategories'].map((n) => [n, (n === 'account' && account?.id) || params.get(n) || '']),
  ) as Filtering
  const set = (name: string, value: string) => {
    // From the address bar: the router renders later, and a second choice would undo the first.
    const next = new URLSearchParams(window.location.search)
    if (value) next.set(name, value)
    else next.delete(name)
    // It belongs to the category chosen before.
    if (name === 'category') next.delete('subcategories')
    setParams(next, { replace: true })
  }

  const list = useInfiniteQuery({
    queryKey: ['operations', space.id, 'list', filters],
    initialPageParam: '',
    queryFn: async ({ pageParam }) => {
      const { q, account, category, subcategories, payee, side, currency, state, only, from, to } = filters
      const query = {
        ...(q && { text: q }),
        ...(account && { account }),
        ...(category && { category }),
        ...(subcategories && { subcategories: true }),
        ...(payee && { payee }),
        ...(side && { side: side as 'spent' | 'received' }),
        ...(currency && { currency }),
        ...(state && { state: state as Operation['state'] }),
        ...(only && { only: only as 'uncategorised' | 'awaiting' }),
        ...(from && { from }),
        ...(to && { to }),
        ...(pageParam && { cursor: pageParam }),
        limit: 500,
      }
      return (await api.GET('/spaces/{space}/operations', { params: { path: { space: space.id }, query } })).data!
    },
    getNextPageParam: (last) => last.next_cursor,
    placeholderData: keepPreviousData,
    // Kept while one operation is looked at, so that the way back is at once.
    gcTime: 30 * 60_000,
  })
  // Pages shift when something is entered between two of them: each operation once.
  const operations = [...new Map(list.data?.pages.flatMap((p) => p.operations).map((o) => [o.id, o])).values()]
  // Still the answer to the filters before: its figures are not those of these.
  const old = list.isPlaceholderData
  const first = list.data?.pages[0]

  const key = location.pathname + location.search
  const navigation = useNavigationType()
  const [back] = useState(() => (navigation === 'POP' ? places.get(key) : undefined))
  // Heights of other filters say nothing of these rows.
  const heights = useMemo(() => (back && places.get(key)?.heights) || new Map<number, number>(), [key, back])
  const ready = !!books && !!first
  const restored = useRef(false)
  useLayoutEffect(() => {
    if (!ready || !back || restored.current) return
    restored.current = true
    window.scrollTo(0, back.y)
    // After the title of the screen has taken the focus.
    requestAnimationFrame(() => {
      window.scrollTo(0, back.y)
      document.querySelector<HTMLElement>(`a[data-id="${back.row}"]`)?.focus({ preventScroll: true })
    })
  }, [ready, back])

  /** Before leaving for an operation. */
  function remember(row: string) {
    let chunk = 0
    for (const element of document.querySelectorAll<HTMLElement>('[data-chunk]')) {
      const n = Number(element.dataset.chunk)
      if (element.childElementCount) heights.set(n, element.offsetHeight)
      if (element.querySelector(`a[data-id="${row}"]`)) chunk = n
    }
    places.set(key, { y: window.scrollY, row, chunk, heights })
  }

  // Asked to search, by the R key.
  const asked = (location.state as { search?: boolean } | null)?.search
  useEffect(() => {
    // Not on the way back, which has its own row to return to.
    if (asked && navigation !== 'POP') requestAnimationFrame(() => searchField.current?.focus())
  }, [asked, location.key])

  const focused = () => {
    const id = document.activeElement?.closest<HTMLElement>('a[data-id]')?.dataset.id
    return operations.find((o) => o.id === id)
  }
  const editable = (o: Operation) => canEdit(books?.accounts.get(o.account_id))
  useKeys({
    e: () => {
      const o = focused()
      if (!o || !editable(o)) return
      remember(o.id)
      navigate(`/operations/${o.id}/edit`)
    },
    d: () => {
      const o = focused()
      if (o && !o.transfer && editable(o)) navigate(`/operations/new?copy=${o.id}`)
    },
    p: () => {
      const o = focused()
      if (!o || !editable(o) || (o.status !== 'entered' && o.status !== 'cleared')) return
      transition(space.id, o, o.status === 'entered' ? 'clear' : 'unclear')
        .catch((error) => toast({ message: errorText(t, error) }))
        .finally(refresh)
    },
  })

  function arrows(event: KeyboardEvent<HTMLDivElement>) {
    const step = event.key === 'ArrowDown' ? 1 : event.key === 'ArrowUp' ? -1 : 0
    const row = (event.target as Element).closest<HTMLElement>('a[data-id]')
    if (!step || !row || event.altKey || event.ctrlKey || event.metaKey) return
    const rows = [...event.currentTarget.querySelectorAll<HTMLElement>('a[data-id]')]
    const next = rows[rows.indexOf(row) + step]
    event.preventDefault()
    next?.focus({ preventScroll: true })
    next?.scrollIntoView({ block: 'nearest' })
  }

  const filtered = names.some((n) => filters[n] && !(n === 'account' && account))
  const failure = list.error ?? queries.find((q) => q.error && !q.data)?.error

  return (
    <div className="operations">
      <div className="toolbar">
        <SearchField field={searchField} value={filters.q} onChange={(q) => set('q', q)} />
        <Button onPress={undo}>
          <Undo2 aria-hidden="true" />
          {t('undo')}
        </Button>
      </div>
      <Waiting account={account?.id} />
      {offline && kept.data && <p className="hint">{t('olderNeedsNetwork', { date: writtenDate(kept.data.data.from) })}</p>}
      {books && <Filters filters={filters} set={set} books={books} fixedAccount={!!account} payee={operations[0]?.payee} />}
      {!books || !first ? (
        failure ? (
          <Card className="empty">
            <h2>{t('listFailed')}</h2>
            <ErrorMessage error={failure} />
            <Button
              onPress={() => {
                void list.refetch()
                queries.forEach((q) => void q.refetch())
              }}
            >
              {t('retry')}
            </Button>
          </Card>
        ) : (
          <div className="card loading" role="status">
            <span className="sr-only">{t('loadingOperations')}</span>
            <i />
            <i />
            <i />
          </div>
        )
      ) : operations.length === 0 ? (
        <Card className="empty">
          {filtered ? (
            <>
              <h2>{t('noMatch')}</h2>
              <Button onPress={() => setParams({}, { replace: true })}>{t('clearFilters')}</Button>
            </>
          ) : (
            <>
              <h2>{t('noOperation')}</h2>
              <p>{t('firstOperation')}</p>
              {(!account || canEdit(account)) && (
                <Link to={account ? `/operations/new?account=${account.id}` : '/operations/new'} className="button primary">
                  {t('enterExpense')}
                </Link>
              )}
            </>
          )}
        </Card>
      ) : (
        <>
          <div
            className={old ? 'old' : undefined}
            aria-busy={old}
            onKeyDown={arrows}
            onClickCapture={(event) => {
              const row = (event.target as Element).closest<HTMLElement>('a[data-id]')
              if (row) remember(row.dataset.id!)
            }}
          >
            {Array.from({ length: Math.ceil(operations.length / chunkSize) }, (_, n) => {
              const start = n * chunkSize
              const part = operations.slice(start, start + chunkSize)
              const next = operations[start + chunkSize]
              return (
                <Chunk key={`${key} ${n}`} n={n} heights={heights} estimate={part.length * 70} near={Math.abs(n - (back?.chunk ?? 0)) <= 1}>
                  <OperationDays
                    operations={part}
                    today={today()}
                    level="h2"
                    before={start}
                    total={first.count}
                    continued={start > 0 && dayOf(operations[start - 1]) === dayOf(part[0])}
                    continues={!!next && dayOf(next) === dayOf(part[part.length - 1])}
                    space={space.id}
                    {...books}
                  />
                </Chunk>
              )
            })}
          </div>
          {list.hasNextPage ? (
            <More pages={list.data!.pages.length} busy={list.isFetchingNextPage} error={list.error} load={() => void list.fetchNextPage()} />
          ) : (
            <p className="hint end">{t('endOfList')}</p>
          )}
          {!old && <section className="card summary" aria-label={t('selection')}>
            <p className="count">{t('nOperations', { count: first.count, formatted: new Intl.NumberFormat(i18n.language).format(first.count) })}</p>
            <p className="hint">
              {books.categories.get(filters.category)
                ? t('totalOfLines', { category: books.categories.get(filters.category)!.name })
                : filters.category || filters.side
                  ? t('totalOfMatching')
                  : t('totalPosted')}
            </p>
            <p className="values">
              {first.totals.map((m) => (
                <Money key={m.currency} value={m.amount} currency={m.currency} signed />
              ))}
              {first.totals_out_of_range?.map((currency) => (
                <span key={currency} className="out-of-range">
                  {t('outOfRange', { currency })}
                </span>
              ))}
            </p>
          </section>}
        </>
      )}
    </div>
  )
}

/** Its rows are in the page only near the screen; elsewhere an empty space of the same height. */
export function Chunk({ n, heights, estimate, near, children }: { n: number; heights: Map<number, number>; estimate: number; near: boolean; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null)
  const [shown, setShown] = useState(near)
  useEffect(() => {
    const element = ref.current!
    const observer = new IntersectionObserver(
      (entries) => {
        // What has the focus stays, wherever it is.
        const keep = entries[entries.length - 1].isIntersecting || element.contains(document.activeElement)
        if (!keep && element.childElementCount && element.offsetHeight) heights.set(n, element.offsetHeight)
        setShown(keep)
      },
      { rootMargin: '1000px 0px' },
    )
    observer.observe(element)
    return () => observer.disconnect()
  }, [n, heights])
  return (
    <div ref={ref} data-chunk={n} style={shown ? undefined : { height: heights.get(n) ?? estimate }}>
      {shown && children}
    </div>
  )
}

/** Asks for the next page as its place comes near. */
export function More({ pages, busy, error, load }: { pages: number; busy: boolean; error: unknown; load: () => void }) {
  const { t } = useTranslation()
  const ref = useRef<HTMLDivElement>(null)
  const latest = useRef({ busy, error, load })
  useEffect(() => {
    latest.current = { busy, error, load }
  })
  // Watched again after each page: still in sight, it asks again.
  useEffect(() => {
    const observer = new IntersectionObserver(
      ([entry]) => entry.isIntersecting && !latest.current.busy && !latest.current.error && latest.current.load(),
      { rootMargin: '1500px 0px' },
    )
    observer.observe(ref.current!)
    return () => observer.disconnect()
  }, [pages])
  return (
    <div ref={ref} className="more-rows" role="status">
      {error ? (
        <>
          <ErrorMessage error={error} />
          <Button onPress={load}>{t('retry')}</Button>
        </>
      ) : (
        <span className="hint">{t('loadingOperations')}</span>
      )}
    </div>
  )
}

function SearchField({ field, value, onChange }: { field: RefObject<HTMLInputElement | null>; value: string; onChange: (text: string) => void }) {
  const { t } = useTranslation()
  const [text, setText] = useState(value)
  const [seen, setSeen] = useState(value)
  // Removed or changed from elsewhere.
  if (value !== seen) {
    setSeen(value)
    if (value !== text.trim()) setText(value)
  }
  const latest = useRef(onChange)
  useEffect(() => {
    latest.current = onChange
  })
  useEffect(() => {
    if (text.trim() === value) return
    const timer = setTimeout(() => latest.current(text.trim()), 250)
    return () => clearTimeout(timer)
  }, [text, value])
  return (
    <label className="search">
      <Search aria-hidden="true" />
      <input
        ref={field}
        type="search"
        aria-label={t('searchOperations')}
        placeholder={t('searchShort')}
        maxLength={100}
        value={text}
        onChange={(event) => setText(event.target.value)}
      />
    </label>
  )
}

function Filters({ filters, set, books, fixedAccount, payee }: {
  filters: Filtering
  set: (name: string, value: string) => void
  books: Books
  fixedAccount: boolean
  /** The name behind the payee filter, as the operations found carry it. */
  payee?: string
}) {
  const { t, i18n } = useTranslation()
  const states = { planned: t('statePlanned'), posted: t('statePosted'), cancelled: t('stateCancelled') }
  const said: Record<(typeof names)[number], () => string> = {
    q: () => (i18n.language === 'fr' ? `« ${filters.q} »` : `“${filters.q}”`),
    account: () => books.accounts.get(filters.account)?.name ?? '?',
    category: () => {
      if (filters.category === 'none') return t('noCategory')
      const name = books.categories.get(filters.category)?.name ?? '?'
      return filters.subcategories ? t('withSubcategories', { category: name }) : name
    },
    payee: () => (filters.payee === 'none' ? t('noPayee') : (payee ?? '?')),
    side: () => t(filters.side === 'received' ? 'receivedSide' : 'spent'),
    currency: () => filters.currency,
    state: () => states[filters.state as keyof typeof states] ?? filters.state,
    only: () => t(filters.only === 'awaiting' ? 'onlyAwaiting' : 'onlyUncategorised'),
    from: () => t('fromDay', { date: writtenDate(filters.from) }),
    to: () => t('toDay', { date: writtenDate(filters.to) }),
  }
  const used = names.filter((n) => filters[n] && !(n === 'account' && fixedAccount))
  const id = useId()
  // The label apart from the list: around it, its name would take in every option.
  const choice = (name: (typeof names)[number], label: string, options: (readonly [string, string])[]) => (
    <div className="field">
      <label htmlFor={`${id}${name}`}>{label}</label>
      <select id={`${id}${name}`} value={filters[name]} onChange={(event) => set(name, event.target.value)}>
        <option value="">{t('all')}</option>
        {options.map(([value, text]) => (
          <option key={value} value={value}>
            {text}
          </option>
        ))}
      </select>
    </div>
  )
  return (
    <>
      <details className="filters">
        <summary className="button plain">
          <SlidersHorizontal aria-hidden="true" />
          {t('filters')}
        </summary>
        <div className="card">
          {!fixedAccount && choice('account', t('account'), [...books.accounts.values()].map((a) => [a.id, a.name]))}
          {choice('category', t('category'), [
            ['none', t('noCategory')],
            ...tree([...books.categories.values()]).map((c) => [c.id, c.parent_id ? `\u2003${c.name}` : c.name] as const),
          ])}
          {choice('state', t('state'), Object.entries(states))}
          <label className="field">
            <span>{t('dateFrom')}</span>
            <input type="date" value={filters.from} onChange={(event) => set('from', event.target.value)} />
          </label>
          <label className="field">
            <span>{t('dateTo')}</span>
            <input type="date" value={filters.to} onChange={(event) => set('to', event.target.value)} />
          </label>
        </div>
      </details>
      {used.length > 0 && (
        <ul className="chips" aria-label={t('filtersInUse')}>
          {used.map((n) => (
            <li key={n}>
              <Button className="chip" aria-label={t('removeFilter', { filter: said[n]() })} onPress={() => set(n, '')}>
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
