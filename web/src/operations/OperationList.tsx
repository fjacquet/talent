// All operations, or those of one account: by day, searched and filtered, however long the list is.
import { keepPreviousData, useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { FileUp, ListChecks, Search, Undo2 } from 'lucide-react'
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type ReactNode, type RefObject } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useLocation, useNavigate, useNavigationType, useSearchParams } from 'react-router'
import { api, type Operation } from '../api/client'
import { useBooks, useRefresh, type Account } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { today } from '../lib/dateInput'
import { useKeys } from '../lib/shortcuts'
import { CompleteFrom, useCopy, useOffline, Waiting } from '../offline/Offline'
import { Page } from '../shell/Page'
import { BackLink } from '../ui/BackLink'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { ErrorMessage } from '../ui/ErrorMessage'
import { errorText } from '../ui/errorText'
import { Money } from '../ui/Money'
import { useToast } from '../ui/Toast'
import { useWide } from '../ui/useWide'
import { canEdit, transition } from './actions'
import { companions, FilterBar, names, type Filtering } from './FilterBar'
import { dayOf, OperationDays } from './OperationRow'
import { RunningCurve } from './RunningCurve'
import { writtenDate } from './fields'
import { parseSearch } from './search'
import { SelectionBar } from './SelectionBar'
import { most, tickable } from './filing'
import { useUndo } from './UndoDialog'

export function OperationsScreen() {
  const { t } = useTranslation()
  const offline = useOffline()
  const undo = useUndo()
  // Asked for by a project, to fill it.
  const asked = (useLocation().state as { selecting?: boolean } | null)?.selecting
  const [selecting, setSelecting] = useState(!!asked)
  return (
    <Page
      title={t('allOperationsTitle')}
      actions={[
        { label: t('select'), icon: ListChecks, disabled: offline || selecting, onPress: () => setSelecting(true) },
        { label: t('import'), icon: FileUp, to: '/import', disabled: offline },
        { label: t('undo'), icon: Undo2, disabled: offline, onPress: undo },
      ]}
    >
      <BackLink />
      <Operations onSelected={selecting ? () => setSelecting(false) : undefined} />
    </Page>
  )
}

/** The filters of the address as the list is asked for. */
function queryOf(filters: Filtering) {
  const { q, account, among, project, category, subcategories, payee, alias, side, currency, state, only, from, to, budget, line, date } = filters
  return {
    ...parseSearch(q),
    ...(account && { account }),
    ...(among && { among: among.split(',') }),
    ...(project && { project }),
    ...(category && { category }),
    ...(subcategories && { subcategories: true }),
    ...(payee && { payee }),
    ...(alias && { alias }),
    ...(side && { side: side as 'spent' | 'received' }),
    ...(currency && { currency }),
    ...(state && { state: state as Operation['state'] }),
    ...(only && { only: only as 'uncategorised' | 'awaiting' | 'unmatched' }),
    ...(from && { from }),
    ...(to && { to }),
    ...(budget && { budget, line, date }),
  }
}

/** Rows rendered together: with the margin below, fewer than 200 are ever in the page. */
export const chunkSize = 40

/** Where a list was left for one of its operations, so that coming back finds the same place. */
type Place = { y: number; row: string; chunk: number; heights: Map<number, number>; unfolded: boolean }
const places = new Map<string, Place>()

/** `onSelected`: several are being chosen, and it ends that. */
export function Operations({ account, onSelected }: { account?: Account; onSelected?: () => void }) {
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
  const offline = useOffline()
  const kept = useCopy(offline)

  const filters = Object.fromEntries(
    [...names, ...companions].map((n) => [n, (n === 'account' && account?.id) || params.get(n) || '']),
  ) as Filtering
  const set = (values: Partial<Filtering>) => {
    // From the address bar: the router renders later, and a second choice would undo the first.
    const next = new URLSearchParams(window.location.search)
    for (const [name, value] of Object.entries(values)) {
      if (value) next.set(name, value)
      else next.delete(name)
    }
    setParams(next, { replace: true, state: location.state })
  }

  const list = useInfiniteQuery({
    queryKey: ['operations', space.id, 'list', filters],
    initialPageParam: '',
    queryFn: async ({ pageParam }) => {
      const query = { ...queryOf(filters), ...(pageParam && { cursor: pageParam }), limit: 500 }
      return (await api.GET('/spaces/{space}/operations', { params: { path: { space: space.id }, query } })).data!
    },
    getNextPageParam: (last) => last.next_cursor,
    placeholderData: keepPreviousData,
  })
  // What a budget line, or the rest of a budget, still has to come: apart, the list being of what is spent.
  const planned = useQuery({
    queryKey: ['operations', space.id, 'planned', filters],
    enabled: !!filters.budget && !filters.state && !offline,
    // shortcut: one page; what is planned reaches 45 days ahead, page it if a line ever holds 500.
    queryFn: async () => {
      const query = { ...queryOf(filters), state: 'planned' as const, limit: 500 }
      return (await api.GET('/spaces/{space}/operations', { params: { path: { space: space.id }, query } })).data!
    },
  })
  const [ticked, setTicked] = useState<ReadonlyMap<string, Operation>>(new Map())
  // What the filters no longer show is not chosen out of sight; nor is anything once the choice has ended.
  const chosenFor = onSelected ? JSON.stringify(filters) : ''
  const [chosenWith, setChosenWith] = useState(chosenFor)
  if (chosenWith !== chosenFor) {
    setChosenWith(chosenFor)
    setTicked(new Map())
  }
  const offered = (o: Operation) => tickable(o, books?.accounts.get(o.account_id))
  const pick = onSelected && {
    ticked: (id: string) => ticked.has(id),
    offered,
    onTick: (o: Operation, on: boolean) =>
      setTicked((before) => {
        const next = new Map(before)
        if (on) next.set(o.id, o)
        else next.delete(o.id)
        return next
      }),
  }
  async function tickAll() {
    const all = new Map<string, Operation>()
    let cursor: string | undefined
    do {
      const query = { ...queryOf(filters), ...(cursor && { cursor }), limit: 500 }
      const page = (await api.GET('/spaces/{space}/operations', { params: { path: { space: space.id }, query } })).data!
      page.operations.filter(offered).forEach((o) => all.set(o.id, o))
      cursor = page.next_cursor
      // One more than can be changed is enough to say that there are too many.
    } while (cursor && all.size <= most)
    setTicked(all)
  }
  const coming = planned.data?.count ? planned.data : undefined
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
  // Known at the first render: the way back scrolls to where the fold was left, open or not.
  const [unfolded, setUnfolded] = useState(!!back?.unfolded)
  const wide = useWide()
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
    places.set(key, { y: window.scrollY, row, chunk, heights, unfolded })
  }

  // Asked to search, by the R key.
  const asked = (location.state as { search?: boolean } | null)?.search
  useEffect(() => {
    // Not on the way back, which has its own row to return to.
    if (asked && navigation !== 'POP') requestAnimationFrame(() => searchField.current?.focus())
  }, [asked, location.key])

  const focused = () => {
    const id = document.activeElement?.closest<HTMLElement>('a[data-id]')?.dataset.id
    return [...operations, ...(coming?.operations ?? [])].find((o) => o.id === id)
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
      // As the button of the detail, which is not there without network.
      if (o && !offline && !o.transfer && editable(o)) navigate(`/operations/new?copy=${o.id}`)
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

  /** Before a row of either list is left for its operation. */
  const leaving = (event: { target: EventTarget }) => {
    const row = (event.target as Element).closest<HTMLElement>('a[data-id]')
    if (row) remember(row.dataset.id!)
  }

  const filtered = names.some((n) => filters[n] && !(n === 'account' && account))
  const failure = list.error ?? queries.find((q) => q.error && !q.data)?.error
  // On a phone the plain list keeps what is to come in one line. Newest first: it is the start of the list.
  const now = today()
  const ahead = wide || filtered ? [] : operations.filter((o) => dayOf(o) > now)
  const shown = ahead.length ? operations.filter((o) => dayOf(o) <= now) : operations

  return (
    <div className="operations">
      <div className="toolbar">
        <SearchField field={searchField} value={filters.q} onChange={(q) => set({ q })} />
        {/* The list of all has it in the actions of its page. */}
        {account && (
          <Button isDisabled={offline} onPress={undo} aria-describedby={offline ? 'undo-offline' : undefined}>
            <Undo2 aria-hidden="true" />
            {t('undo')}
          </Button>
        )}
      </div>
      {books && <FilterBar filters={filters} set={set} books={books} fixedAccount={!!account} payee={filters.payee && !old ? operations[0]?.payee : undefined} />}
      {offline && (
        <p className="hint" id="undo-offline">
          {account ? t('undo') : `${t('import')}, ${t('undo')}`} : {t('needsNetwork')}
        </p>
      )}
      <Waiting account={account?.id} />
      {offline && kept && <p className="hint">{t('olderNeedsNetwork', { date: writtenDate(kept.data.from) })}</p>}
      {onSelected ? <SelectionBar ticked={[...ticked.values()]} onAll={tickAll} onDone={onSelected} /> : !account && <RunningCurve filters={filters} />}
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
        coming ? null : <Card className="empty">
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
            onClickCapture={leaving}
          >
            {ahead.length > 0 && (
              <details className="fold" open={unfolded} onToggle={(event) => setUnfolded(event.currentTarget.open)}>
                <summary>
                  <h2>
                    {t('comingUp')} ({ahead.length})
                  </h2>
                </summary>
                <OperationDays operations={ahead} today={now} total={first.count} space={space.id} pick={pick} {...books} />
              </details>
            )}
            {Array.from({ length: Math.ceil(shown.length / chunkSize) }, (_, n) => {
              const start = n * chunkSize
              const part = shown.slice(start, start + chunkSize)
              const next = shown[start + chunkSize]
              return (
                <Chunk key={`${key} ${n}`} n={n} heights={heights} estimate={part.length * 70} near={Math.abs(n - (back?.chunk ?? 0)) <= 1}>
                  <OperationDays
                    operations={part}
                    today={now}
                    level="h2"
                    before={ahead.length + start}
                    total={first.count}
                    continued={start > 0 && dayOf(shown[start - 1]) === dayOf(part[0])}
                    continues={!!next && dayOf(next) === dayOf(part[part.length - 1])}
                    space={space.id}
                    pick={pick}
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
              {filters.budget && filters.state === 'planned'
                ? t('totalPlanned')
                : books.categories.get(filters.category)
                ? t('totalOfLines', { category: books.categories.get(filters.category)!.name })
                : filters.category || filters.side || filters.budget
                  ? t('totalOfMatching')
                  : t('totalPosted')}
            </p>
            <Totals page={first} />
            <CompleteFrom from={filters.from} />
          </section>}
        </>
      )}
      {planned.error && <ErrorMessage error={planned.error} />}
      {books && coming && (
        <section aria-label={t('stillPlanned')} onKeyDown={arrows} onClickCapture={leaving}>
          <h2>{t('stillPlanned')}</h2>
          <OperationDays operations={coming.operations} today={today()} total={coming.count} space={space.id} {...books} />
          <div className="card summary">
            <p className="hint">{t('totalPlanned')}</p>
            <Totals page={coming} />
          </div>
        </section>
      )}
    </div>
  )
}

function Totals({ page }: { page: Pick<components['schemas']['Page'], 'totals' | 'totals_out_of_range'> }) {
  const { t } = useTranslation()
  return (
    <p className="values">
      {page.totals.map((m) => (
        <Money key={m.currency} value={m.amount} currency={m.currency} signed />
      ))}
      {page.totals_out_of_range?.map((currency) => (
        <span key={currency} className="out-of-range">
          {t('outOfRange', { currency })}
        </span>
      ))}
    </p>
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
