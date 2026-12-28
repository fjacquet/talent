// The answers of the API, computed from a copy. Only what the screens read without network.
import type { Operation } from '../api/client'
import type { components } from '../api/schema'
import { add, D, parseMoney, type Money } from '../money/money'

export type Books = components['schemas']['Copy']
type Profile = components['schemas']['Profile']

/** The copy of one person in one space, with who they are and when the server last confirmed it. */
export type Stored = {
  key: string
  me: Profile
  space: string
  etag: string
  /** When the server last confirmed it, when that was asked, and what the server called the time. */
  at: number
  asked: number
  date: number
  data: Books
}

const thirtyDays = 30 * 24 * 60 * 60 * 1000
export const fresh = (copy: Pick<Stored, 'at'>, now = Date.now()) => now - copy.at <= thirtyDays

const day = (o: Operation) => (o.operated_on ?? o.booked_on)!
const fold = (text: string) =>
  text.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase().replaceAll('œ', 'oe').replaceAll('æ', 'ae')

function sums(amounts: Money[]): Money[] {
  const total = new Map<string, Money>()
  for (const m of amounts) total.set(m.currency, add(total.get(m.currency) ?? parseMoney('0', m.currency), m))
  return [...total.keys()].sort().map((c) => total.get(c)!)
}

// The filters known here. Another one gets no answer rather than a list that ignores it.
const filters = [
  ...['account', 'category', 'subcategories', 'payee', 'currency', 'state', 'text', 'from', 'to', 'limit', 'cursor'],
  ...['amount_gt', 'amount_gte', 'amount_lt', 'amount_lte', 'or_amount', 'amount_currency'],
]

function page(books: Books, query: URLSearchParams) {
  if ([...query.keys()].some((name) => !filters.includes(name))) return undefined
  const q = Object.fromEntries(query)
  const parent = new Map(books.categories.map((c) => [c.id, c.parent_id]))
  const lines = (o: Operation) =>
    o.splits.filter(
      (s) =>
        s.kind === 'category' &&
        (q.category === 'none' ? !s.category_id : s.category_id === q.category || (!!q.subcategories && parent.get(s.category_id ?? '') === q.category)),
    )
  const text = q.text && fold(q.text)
  const size = (o: Operation) => new D(o.amount.amount).abs()
  const found = books.operations.filter(
    (o) =>
      (!q.account || o.account_id === q.account) &&
      (!q.category || lines(o).length > 0) &&
      (!q.payee || (q.payee === 'none' ? !o.payee_id : o.payee_id === q.payee)) &&
      (!q.currency || o.amount.currency === q.currency) &&
      (!q.amount_currency || o.amount.currency === q.amount_currency) &&
      (!q.amount_gt || size(o).gt(q.amount_gt)) &&
      (!q.amount_gte || size(o).gte(q.amount_gte)) &&
      (!q.amount_lt || size(o).lt(q.amount_lt)) &&
      (!q.amount_lte || size(o).lte(q.amount_lte)) &&
      (!q.state || o.state === q.state) &&
      (!q.from || day(o) >= q.from) &&
      (!q.to || day(o) <= q.to) &&
      (!text || fold(o.payee ?? '').includes(text) || fold(o.note ?? '').includes(text) || (!!q.or_amount && size(o).eq(q.or_amount))),
  )
  const counted = (o: Operation) => (q.category ? sums(lines(o).map((s) => s.amount))[0] : o.amount)
  const start = q.cursor ? found.findIndex((o) => o.id === q.cursor) + 1 : 0
  const end = start + Number(q.limit || 100)
  return {
    operations: found.slice(start, end).map((o) => (q.category ? { ...o, matching_amount: counted(o) } : o)),
    count: found.length,
    totals: sums(found.filter((o) => o.state === 'posted').map(counted)),
    ...(end < found.length && { next_cursor: found[end - 1].id }),
  }
}

/** As the server does it: a category of one sense keeps its lines on its side, else the sign and `refund`. */
function summary(books: Books, query: URLSearchParams) {
  const from = query.get('from') ?? ''
  const to = query.get('to') ?? '9999-12-31'
  const senses = new Map(books.categories.map((c) => [c.id, c.sense]))
  const spent: Money[] = []
  const received: Money[] = []
  for (const o of books.operations) {
    if (o.state !== 'posted' || day(o) < from || day(o) > to) continue
    for (const s of o.splits.filter((s) => s.kind === 'category' && !s.excluded)) {
      const sense = senses.get(s.category_id ?? '')
      const out = sense === 'expense' || (sense !== 'income' && s.amount.amount.startsWith('-') !== s.refund)
      const currency = o.amount.currency
      // Both sides of a currency that moved, one of them perhaps at zero.
      spent.push(out ? s.amount : parseMoney('0', currency))
      received.push(out ? parseMoney('0', currency) : s.amount)
    }
  }
  const taken = sums(received)
  return {
    currencies: sums(spent).map((m, i) => ({
      spent: parseMoney(m.amount.startsWith('-') ? m.amount.slice(1) : /[1-9]/.test(m.amount) ? `-${m.amount}` : m.amount, m.currency),
      received: taken[i],
    })),
  }
}

/** What the device keeps of `/me`: not the time of the last backup, which would later count as said now. */
export const toKeep = (me: Stored['me']): Stored['me'] => ({ ...me, spaces: me.spaces.map(({ last_backup_at: _, ...space }) => space) })

/** What the server would answer to a reading of `path`, after `/api/v1`; undefined when the copy cannot say. */
export function answer(copy: Stored, path: string, query: URLSearchParams): unknown {
  if (path === '/me') return copy.me
  const [, space, rest] = path.match(/^\/spaces\/([^/]+)(\/.*)$/) ?? []
  if (space !== copy.space) return undefined
  const books = copy.data
  if (rest === '/accounts') {
    const { accounts, totals, totals_out_of_range, unpriced } = books
    return { accounts, totals, totals_out_of_range, unpriced }
  }
  if (rest === '/categories') return { categories: books.categories }
  if (rest === '/payees') {
    const prefix = fold((query.get('prefix') ?? '').trim())
    return { payees: books.payees.filter((p) => fold(p.name).startsWith(prefix)).slice(0, 10), guess: {} }
  }
  if (rest === '/operations') return page(books, query)
  if (rest === '/summary') return summary(books, query)
  const id = rest.match(/^\/operations\/([^/]+)$/)?.[1]
  return id ? books.operations.find((o) => o.id === id) : undefined
}
