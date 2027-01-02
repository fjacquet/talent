// The parts of the import screens that need no screen.
import { readIban } from '../accounts/iban'
import type { Account } from '../api/queries'
import type { components } from '../api/schema'
import type { BillStart } from '../bills/bill'
import { parseDateInput } from '../lib/dateInput'
import { D, parseMoney, type Money } from '../money/money'
import { canEdit } from '../operations/actions'

export type Preview = components['schemas']['Preview']
export type PreviewAccount = components['schemas']['PreviewAccount']
export type Row = components['schemas']['PreviewRow']
export type Choice = components['schemas']['Choice']
type Result = components['schemas']['ImportResult']
type Taken = { id: string; file_name: string; added: number; linked: number; known: number; ignored: number; rejected: number }
/** What the screen after an import says: of one file, or of several imported in one press. */
export type Outcome = { result?: Result; taken: Taken; files?: number; gaps?: number; lacking?: boolean; reasons?: Partial<Record<Reason, number>> }
export type Reason = components['schemas']['ImportReason']

/** Something to look at before writing: a batch stops there. */
export const needsLooking = (p: Preview) =>
  !!(p.unproven || p.accounts?.some((a) => !a.account_id || a.unsure) || p.positions?.length || p.counts?.check || p.counts?.rejected || p.edge_day || p.unlinked || p.waiting)

/** What the entry form starts with, of a row that was not read: nothing that the file did not say. */
export function entryStart(row: Row, preview: Preview, accounts: Account[]): BillStart {
  const own = (a: Account) => !!preview.accounts?.some((p) => p.account_id === a.id)
  // Never an amount on an account of another currency.
  const usable = accounts.filter((a) => canEdit(a) && (!row.currency || a.currency === row.currency))
  // Else the only one of this currency that is no loan; with several, the person chooses.
  const others = usable.filter((a) => a.type !== 'loan')
  const account = usable.find(own) ?? (row.currency && others.length === 1 ? others[0] : undefined)
  const day = row.operated_on || row.booked_on
  return {
    ...(account && { account_id: account.id }),
    ...(account && row.amount && { amount: row.amount }),
    ...(day && { operated_on: day }),
    splits: [],
  }
}

/** Oldest first, by name when two begin the same day. One with no period goes first: it says why at once. */
export const byPeriod = <T extends { name: string; from?: string }>(files: T[]) =>
  inOrder(files).sort((a, b) => (a.from ?? '').localeCompare(b.from ?? ''))

/** Two imports of a batch, told as one. The balances are the latest of each account. */
export function together(before: Outcome | undefined, next: Outcome): Outcome {
  // A gap that a later file makes up must still be told.
  const gap = next.result?.accounts.some((a) => a.bank.amount !== a.talent.amount) ? 1 : 0
  if (!before) return { ...next, gaps: gap }
  const sum = <K extends 'added' | 'linked' | 'known' | 'ignored' | 'rejected'>(k: K) => before.taken[k] + next.taken[k]
  const reasons = { ...before.reasons }
  for (const [k, n] of Object.entries(next.reasons ?? {}) as [Reason, number][]) reasons[k] = (reasons[k] ?? 0) + n
  const accounts = new Map([...(before.result?.accounts ?? []), ...(next.result?.accounts ?? [])].map((a) => [a.account_id, a]))
  return {
    taken: { ...next.taken, added: sum('added'), linked: sum('linked'), known: sum('known'), ignored: sum('ignored'), rejected: sum('rejected') },
    result: next.result && {
      ...next.result,
      uncategorised: (before.result?.uncategorised ?? 0) + next.result.uncategorised,
      awaiting: (before.result?.awaiting ?? 0) + next.result.awaiting,
      accounts: [...accounts.values()],
      // Files may overlap: a row refused in two of them would count twice.
      missing: undefined,
    },
    files: (before.files ?? 1) + 1,
    gaps: (before.gaps ?? 0) + gap,
    reasons,
    lacking: before.lacking || !!before.result?.missing?.length || !!next.result?.missing?.length,
  }
}

export type Target = components['schemas']['ImportTarget']
export type Mapping = components['schemas']['Mapping']

/** As the server reads them: 10 MB. */
export const maxBytes = 10 << 20

/** Files are read one after the other in the order of their names, numbers as numbers. */
export const inOrder = <T extends { name: string }>(files: T[]) =>
  files.toSorted((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }))

export const answered = (c?: Choice) => !!c && !!(c.new || c.ignore || c.link || c.transfer)

/** The IBAN of the file that the masked key of an account stands for; the server gives only its end. */
export function ibanIn(text: string, key: string): string | undefined {
  const end = key.replace(/\s*\(\d+\)$/, '').slice(-4)
  if (!/^[A-Z0-9]{4}$/.test(end)) return
  return [...text.matchAll(/\b[A-Z]{2}\d{2}[A-Z0-9]{11,30}\b/g)].map((m) => m[0]).find((iban) => iban.endsWith(end) && readIban(iban))
}

/** A new answer to a row keeps the category and the payee already chosen. */
export const answer = (before: Choice | undefined, given: Pick<Choice, 'new' | 'ignore' | 'link' | 'transfer'>): Choice => {
  const { new: _, ignore: __, link: ___, transfer: ____, ...kept } = before ?? {}
  return { ...kept, ...given }
}

/** What a radio of a doubt stands for. */
export const choiceValue = (c?: Choice) =>
  c?.new ? 'new' : c?.ignore ? 'ignore' : c?.link ? `link:${c.link}` : c?.transfer ? `transfer:${c.transfer}` : ''

export function fromValue(value: string): Pick<Choice, 'new' | 'ignore' | 'link' | 'transfer'> {
  if (value === 'new') return { new: true }
  if (value === 'ignore') return { ignore: true }
  const [kind, id] = value.split(':')
  return kind === 'link' ? { link: id } : { transfer: id }
}

/** How many operations the import makes or confirms, once every doubt is answered. */
export const toImport = (counts: Preview['counts'] = {}) =>
  (counts.new ?? 0) + (counts.link ?? 0) + (counts.check ?? 0) - (counts.left_out ?? 0)

export const dateFormats = ['2006-01-02', '02.01.2006', '02/01/2006', '01/02/2006', '2006/01/02', '02.01.06', '02/01/06'] as const

const patterns: Record<string, [RegExp, string]> = {
  '2006-01-02': [/^(\d{4})-(\d\d)-(\d\d)$/, 'ymd'],
  '02.01.2006': [/^(\d\d)\.(\d\d)\.(\d{4})$/, 'dmy'],
  '02/01/2006': [/^(\d\d)\/(\d\d)\/(\d{4})$/, 'dmy'],
  '01/02/2006': [/^(\d\d)\/(\d\d)\/(\d{4})$/, 'mdy'],
  '2006/01/02': [/^(\d{4})\/(\d\d)\/(\d\d)$/, 'ymd'],
  '02.01.06': [/^(\d\d)\.(\d\d)\.(\d\d)$/, 'dmy'],
  '02/01/06': [/^(\d\d)\/(\d\d)\/(\d\d)$/, 'dmy'],
}

/** The day that a text is under a format of the server, or null. */
export function readDate(text: string, format: string): string | null {
  const [pattern, order] = patterns[format] ?? []
  const m = pattern?.exec(text.trim())
  if (!m) return null
  const part = (letter: string) => m[order.indexOf(letter) + 1]
  const year = part('y')
  return parseDateInput(`${part('d')}.${part('m')}.${year}`, '2000-01-01')
}

/** An amount of a file under a decimal sign, as the server reads it: the other sign groups thousands. */
export function readAmount(text: string, decimal: string): string | null {
  let s = text.replace(/[\s'’\u00a0\u202f]/g, '').replace(decimal === ',' ? /\./g : /,/g, '')
  s = s.replace(decimal, '.').replace(/^\+/, '')
  return /^-?\d+(\.\d+)?$/.test(s) ? s : null
}

export type Read = { date: string | null; amount: Money | null; label: string; raw: { date: string; amount: string } }

/** One row of the sample as the mapping reads it. The server decides; this only shows. */
export function readRow(m: Mapping, cells: string[]): Read {
  const cell = (column?: number) => (column ? (cells[column - 1] ?? '').trim() : '')
  let raw = cell(m.amount)
  let text = readAmount(raw, m.decimal ?? '.')
  if (!m.amount) {
    const debit = cell(m.debit)
    const credit = cell(m.credit)
    // As the server adds them: a debit always leaves, an empty column counts for nothing, and one that
    // is written as zero does not hide the other.
    const read = [debit, credit].map((c) => (c ? readAmount(c, m.decimal ?? '.') : '0'))
    const [out, into] = read.map((value) => new D(value ?? 0))
    raw = !debit || (out.isZero() && credit) ? credit : debit
    text = (debit || credit) && !read.includes(null) && (out.isZero() || into.isZero()) ? into.minus(out.abs()).toFixed() : null
  }
  let amount: Money | null = null
  const currency = m.currency ? cell(m.currency).toUpperCase() : (m.money ?? '')
  if (text && currency) {
    try {
      amount = parseMoney(text, currency)
    } catch {
      amount = null
    }
  }
  return {
    date: readDate(cell(m.date), m.date_format ?? ''),
    amount,
    label: cell(m.payee) || cell(m.text),
    raw: { date: cell(m.date), amount: raw },
  }
}

export const mappingReady = (m: Mapping) =>
  !!(m.date && (m.amount || m.debit || m.credit) && m.date_format && m.decimal && (m.currency || m.money))

/** What the commit writes for a row, as far as the preview alone says. */
export function booked(r: Row): 'none' | 'link' | 'trade' | 'transfer' | 'parts' | 'category' {
  const c = r.choice
  if (c?.ignore || !['new', 'link', 'check'].includes(r.decision)) return 'none'
  if (c?.link || (r.decision === 'link' && !c?.new)) return 'link'
  if (r.trade) return 'trade'
  if (c?.transfer || ((!c?.new || r.kept) && (r.kind || (r.decision === 'new' && r.targets?.length)))) return 'transfer'
  return r.parts && c?.category_id === undefined ? 'parts' : 'category'
}

/** Every reason the server gives, and the sentence that says it. */
export const reasonKeys: Record<components['schemas']['ImportReason'], string> = {
  about_amount: 'importAskAbout',
  in_books: 'importAskBooks',
  match: 'importTagLinked',
  several: 'importAskSame',
  shared_target: 'importAskSame',
  other_source: 'importAskOther',
  same_amount: 'importAskTransfer',
  several_halves: 'importAskTransfer',
  maybe_half: 'importAskTransfer',
  other_half: 'importTagTransfer',
  above_header: 'importRejected_above_header',
  edge_day: 'importDoubt_edge_day',
  unlinked: 'importDoubt_unlinked',
  no_bank_line: 'importDoubt_no_bank_line',
  bank_amount: 'importAskBank',
  investment: 'importRejected_investment',
  amount: 'importRejected_amount',
  date: 'importRejected_date',
  currency: 'importRejected_currency',
  row: 'importRejected_row',
  before_opening: 'importRejected_before_opening',
  account_closed: 'importRejected_account_closed',
  period_locked: 'importRejected_period_locked',
  pending: 'importIgnored_pending',
  reverted: 'importIgnored_reverted',
  declined: 'importIgnored_declined',
  zero: 'importIgnored_zero',
  user: 'importIgnored_user',
  other: 'importIgnored_other',
  other_amount: 'importRejected_other_amount',
  duty_held: 'importRejected_duty_held',
  oversold: 'importRejected_oversold',
  quantity: 'importRejected_quantity',
  kind: 'importRejected_kind',
}

/** A row left out on a doubt, that may be added all the same. */
export const doubtful = (r: Row) => r.reason === 'edge_day' || r.reason === 'unlinked' || r.reason === 'no_bank_line'

/** The rows with those of an answer in their place. A row whose own answer is still on its way keeps what was given. */
export function patched(rows: Row[], changed: Row[], waiting: Set<number>): Row[] {
  const by = new Map(changed.map((r) => [r.position, r]))
  return rows.map((r) => {
    const now = by.get(r.position)
    if (!now) return r
    return waiting.has(r.position) ? { ...now, choice: r.choice, category_id: r.category_id } : now
  })
}

/** The doubts that are a transfer with one operation each: one press answers them all. */
export const singleTransfers = (rows: Row[]) =>
  rows.flatMap((r) => {
    const [first, ...others] = r.targets?.filter((t) => t.kind === 'transfer') ?? []
    if (answered(r.choice) || r.reason !== 'same_amount' || !first?.operation_id || others.length) return []
    return [{ position: r.position, choice: answer(r.choice, { transfer: first.operation_id }) }]
  })
