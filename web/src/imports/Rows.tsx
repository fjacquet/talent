// The rows of a preview: the doubts with their choices in words, and the rest by day.
import { ArrowLeftRight, CircleHelp } from 'lucide-react'
import type { TFunction } from 'i18next'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { Account, Category } from '../api/queries'
import { useSession } from '../auth/session'
import { dateText, today } from '../lib/dateInput'
import { formatMoney, type Money as Amount } from '../money/money'
import { tree } from '../operations/CategoryPicker'
import { Chunk, chunkSize, More } from '../operations/OperationList'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { Disc } from '../ui/Disc'
import { logoUrl } from '../ui/LogoPicker'
import { Money } from '../ui/Money'
import { answer, answered, booked, choiceValue, doubtful, fromValue, reasonKeys, type Choice, type Row, type Target } from './model'
import { Select } from './Select'
import { CategoryOptions } from '../operations/CategoryOptions'

export type Books = { accounts: Map<string, Account>; categories: Map<string, Category> }
export type Pages = { data?: { pages: { rows: Row[] }[] }; hasNextPage: boolean; isFetchingNextPage: boolean; error: unknown; fetchNextPage: () => unknown }

const signed = (m: Amount, language: string) =>
  (m.amount.startsWith('-') ? '−' : '+') + formatMoney({ ...m, amount: m.amount.replace('-', '') }, language)

const rowDay = (r: Row) => r.operated_on || r.booked_on || ''

function dayWords(day: string, language: string) {
  const year = day.slice(0, 4) === today().slice(0, 4) ? undefined : ('numeric' as const)
  return dateText(day, language, { day: 'numeric', month: 'long', year })
}

const titleOf = (r: Row, t: TFunction) =>
  r.trade ? `${t(`trade_${r.trade.kind}`)} · ${r.trade.name}` : r.label ? t(`importLabel_${r.label}`) : r.payee || r.text || t(r.decision === 'rejected' ? 'importRejectedRow' : 'importNoLabel')

/** The quantity that a movement moves; a dividend moves none. */
const quantityOf = (r: Row, t: TFunction) => (r.trade && r.trade.kind !== 'dividend' ? t('importQuantity', { quantity: r.trade.quantity }) : '')

/** One target of a doubt, said as a sentence. */
function said(target: Target, books: Books, t: TFunction, language: string, held?: string) {
  const values = {
    date: target.date ? dayWords(target.date, language) : '',
    name: target.payee || held || books.categories.get(target.category_id ?? '')?.name || t('noCategory'),
    amount: signed(target.amount, language),
    account: books.accounts.get(target.account_id ?? '')?.name ?? t('notShared'),
  }
  if (target.kind === 'same') return t('importTargetSame', values)
  if (target.kind === 'link') return t('importTargetLink', values)
  return t(target.operation_id ? 'importTargetTransfer' : 'importTargetPair', values)
}

function Doubt({ row, books, taken, onChoice }: { row: Row; books: Books; taken: Set<string>; onChoice: (row: Row, choice: Choice, byArrow: boolean) => void }) {
  const { t, i18n } = useTranslation()
  const [arrow, setArrow] = useState(false)
  // An operation the row may be is shown, and is no choice.
  const same = row.targets?.filter((target) => target.kind === 'same') ?? []
  // A side of a transfer that is kept whatever the answer offers no other transfer.
  const targets = row.targets?.filter((target) => target.kind !== 'same' && !(row.kept && target.kind === 'transfer')) ?? []
  // The entry shown is another line's already: two payments are then the likelier, so adding comes first.
  const held = same.some((target) => target.line_date)
  const transfer = targets.some((target) => target.kind === 'transfer')
  const chosen = choiceValue(row.choice)
  const options = [
    ...targets.map((target) => [`${target.kind}:${target.operation_id}`, said(target, books, t, i18n.language, row.trade?.name), target.operation_id!] as const),
    [
      'new',
      t(
        row.reason === 'other_source' || row.reason === 'in_books'
          ? 'importAddAnyway'
          : row.reason === 'bank_amount'
            ? 'importAddKnown'
          : transfer
            ? 'importNotTransfer'
            : targets.length > 1
              ? 'importNoneNew'
              : 'importNoNew',
      ),
      '',
    ] as const,
    ['ignore', t('importLeaveOut'), ''] as const,
  ]
  // « Add it » is the next to last.
  if (held) options.unshift(...options.splice(-2, 1))
  const question =
    row.reason === 'about_amount' ? 'importAskAbout' : row.reason === 'in_books' ? 'importAskBooks' : row.reason === 'other_source' ? 'importAskOther' : row.reason === 'bank_amount' ? 'importAskBank' : transfer ? 'importAskTransfer' : 'importAskSame'
  return (
    <fieldset
      id={`doubt-${row.position}`}
      className={answered(row.choice) ? 'card doubt answered' : 'card doubt'}
      onKeyDown={(event) => setArrow(event.key.startsWith('Arrow'))}
      onPointerDown={() => setArrow(false)}
    >
      <legend>
        <CircleHelp aria-hidden="true" />
        {t(question)}
      </legend>
      <div className="doubt-row">
        <span className="who">
          {t('importInFile', { name: titleOf(row, t) })}
          <small className="hint">{[rowDay(row) && dayWords(rowDay(row), i18n.language), row.trade ? quantityOf(row, t) : !row.label && row.text !== titleOf(row, t) && row.text].filter(Boolean).join(' · ')}</small>
        </span>
        {row.amount && <Money value={row.amount.amount} currency={row.amount.currency} signed />}
      </div>
      {same.map((target) => (
        <p key={target.operation_id} className="hint">
          {said(target, books, t, i18n.language, row.trade?.name)}
          {target.line_date && (
            <>
              <br />
              {t(target.line_text ? 'importHeldByText' : 'importHeldBy', { date: dayWords(target.line_date, i18n.language), text: target.line_text })}
            </>
          )}
        </p>
      ))}
      {options.map(([value, text, operation]) => {
        // Two rows never take one operation.
        const gone = !!operation && taken.has(operation) && chosen !== value
        return (
          <label key={value} className="option">
            <input
              type="radio"
              name={`doubt-${row.position}`}
              checked={chosen === value}
              disabled={gone}
              onChange={() => onChoice(row, answer(row.choice, fromValue(value)), arrow)}
            />
            <span>
              {text}
              {gone && <small className="hint">{t('importTaken')}</small>}
              {/* The bank marks it as a transfer, and this answer books it as none. */}
              {value === 'new' && row.kind && !row.kept && !transfer && <small className="hint">{t('importNewPlain')}</small>}
            </span>
          </label>
        )
      })}
    </fieldset>
  )
}

export function Doubts({ rows, ...rest }: { rows: Row[]; books: Books; taken: Set<string>; onChoice: (row: Row, choice: Choice, byArrow: boolean) => void }) {
  const heights = useMemo(() => new Map<number, number>(), [])
  return (
    <div className="doubts">
      {Array.from({ length: Math.ceil(rows.length / chunkSize) }, (_, n) => (
        <Chunk key={n} n={n} heights={heights} estimate={chunkSize * 260} near={n === 0}>
          {rows.slice(n * chunkSize, (n + 1) * chunkSize).map((row) => (
            <Doubt key={row.position} row={row} {...rest} />
          ))}
        </Chunk>
      ))}
    </div>
  )
}

function RowItem({ row, books, onOpen, onChoice }: { row: Row; books: Books; onOpen: (row: Row) => void; onChoice: (row: Row, choice: Choice) => void }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const { choice, decision } = row
  const open = decision === 'new' || decision === 'link' || decision === 'check'
  const category = books.categories.get(row.category_id ?? '')
  const made = booked(row)
  const leftOut = !!choice?.ignore
  const added = open && doubtful(row)
  let tag = ''
  if (leftOut) tag = t('importTagLeftOut')
  else if (made === 'link') tag = t('importTagLinked')
  else if (made === 'transfer') {
    const other = row.targets?.find((x) => x.kind === 'transfer' && (!choice?.transfer || x.operation_id === choice.transfer))
    tag = other ? t('importTagTransfer', { account: books.accounts.get(other.account_id ?? '')?.name ?? t('notShared') }) : t('importTagAwaiting')
  } else if (added) tag = t('importTagAdded')
  else if (decision === 'known') tag = t('importTagKnown')
  // A doubt is said under the row, with its button.
  else if ((decision === 'ignored' || decision === 'rejected') && !doubtful(row)) tag = t(row.reason ? reasonKeys[row.reason] : 'importRejected_row')

  // A reward moves no money.
  const money = row.trade?.kind === 'reward' ? undefined : row.amount
  const content = (
    <>
      {made === 'transfer' ? (
        <span className="disc disc-slate" aria-hidden="true">
          <ArrowLeftRight />
        </span>
      ) : (
        <Disc name={titleOf(row, t)} logo={logoUrl(space.id, row.logo)} icon={category?.icon ?? (open && !row.payee ? 'tag' : undefined)} color={category?.color} />
      )}
      <span className="who">{titleOf(row, t)}</span>
      <span className="amount">
        {money && (leftOut ? <s><Money value={money.amount} currency={money.currency} signed /></s> : <Money value={money.amount} currency={money.currency} signed />)}
      </span>
      <span className="sub">
        {made === 'category' && (
          <span>{category?.name ?? (row.category_name ? t('importCategoryMade', { name: row.category_name }) : t('noCategory'))}</span>
        )}
        {/* A link keeps what its entry has: nothing is said when that is not one category. */}
        {made === 'link' && category && <span>{category.name}</span>}
        {made === 'parts' && <span>{t('importParts', { count: row.parts })}</span>}
        {row.trade && <span>{quantityOf(row, t)}</span>}
        {tag && <span className="tag">{tag}</span>}
        {row.rule && <span className="tag">{t('importTagRule', { text: row.rule })}</span>}
      </span>
      {/* Said with its reason and the line as read, so that it can be found in the file. */}
      {decision === 'rejected' && row.text && <code className="raw">{row.text}</code>}
    </>
  )
  return (
    <li className={['op', (leftOut || !open) && 'dim'].filter(Boolean).join(' ')} data-row={row.position} lang={i18n.language}>
      {open ? (
        <button type="button" onClick={() => onOpen(row)}>
          {content}
        </button>
      ) : (
        <div className="plain">{content}</div>
      )}
      {!open && !leftOut && doubtful(row) && (
        <p className="hint doubtful">
          {t(reasonKeys[row.reason!])}{' '}
          <Button variant="link" onPress={() => onChoice(row, { new: true })}>
            {t('importAddKnown')}
          </Button>
        </p>
      )}
    </li>
  )
}

/** A page after the other, near the screen only, under the day of each row. */
export function Rows({ list, rows, books, onChoice }: { list: Pages; rows: Row[]; books: Books; onChoice: (row: Row, choice: Choice) => void }) {
  const { t, i18n } = useTranslation()
  const heights = useMemo(() => new Map<number, number>(), [])
  const [opened, setOpened] = useState<number>()
  const row = rows.find((r) => r.position === opened)
  return (
    <>
      {Array.from({ length: Math.ceil(rows.length / chunkSize) }, (_, n) => {
        const start = n * chunkSize
        const part = rows.slice(start, start + chunkSize)
        const next = rows[start + chunkSize]
        const days = [...Map.groupBy(part, rowDay)]
        return (
          <Chunk key={n} n={n} heights={heights} estimate={part.length * 70} near={n <= 1}>
            {days.map(([day, list], i) => {
              const continued = i === 0 && start > 0 && rowDay(rows[start - 1]) === day
              const continues = i === days.length - 1 && !!next && rowDay(next) === day
              return (
                <section key={day}>
                  {!continued && <h3 className="day">{day ? dayWords(day, i18n.language) : t('importNoDate')}</h3>}
                  <ul className={['card ops', continued && 'continued', continues && 'continues'].filter(Boolean).join(' ')}>
                    {list.map((r) => (
                      <RowItem key={r.position} row={r} books={books} onOpen={(r) => setOpened(r.position)} onChoice={onChoice} />
                    ))}
                  </ul>
                </section>
              )
            })}
          </Chunk>
        )
      })}
      {list.hasNextPage && <More pages={list.data!.pages.length} busy={list.isFetchingNextPage} error={list.error} load={() => void list.fetchNextPage()} />}
      {row && <RowDialog row={row} books={books} onChoice={onChoice} onClose={() => setOpened(undefined)} />}
    </>
  )
}

/** What may be changed on a row that will be written: its category, what it joins, or leaving it out. */
function RowDialog({ row, books, onChoice, onClose }: { row: Row; books: Books; onChoice: (row: Row, choice: Choice) => void; onClose: () => void }) {
  const { t, i18n } = useTranslation()
  const { choice } = row
  // Of a grouped entry, each line keeps its own category until one is chosen for all.
  const each = !!row.parts && choice?.category_id === undefined
  const [category, setCategory] = useState(each ? 'each' : (row.category_id ?? ''))
  const made = booked(row)
  const leftOut = !!choice?.ignore
  const linking = row.decision === 'link'
  // Held by a transfer of the file or of the books, or said not to be one.
  const moves = row.decision === 'new' && (!!row.kind || !!row.targets?.some((x) => x.kind === 'transfer'))
  const give = (next: Choice) => {
    onChoice(row, next)
    onClose()
  }
  useEffect(() => setCategory(each ? 'each' : (row.category_id ?? '')), [each, row.category_id])
  return (
    <Dialog title={titleOf(row, t)} onClose={onClose}>
      <p>
        {rowDay(row) && `${dayWords(rowDay(row), i18n.language)} · `}
        {row.amount && <Money value={row.amount.amount} currency={row.amount.currency} signed />}
      </p>
      {row.text && !row.trade && !row.label && row.text !== titleOf(row, t) && <p className="hint bank-text">{row.text}</p>}
      {(made === 'category' || made === 'parts') && (
        <Select
          label={t('category')}
            value={category}
            onChange={(event) => {
              const value = event.target.value
              setCategory(value)
              const { category_id: _, ...rest } = choice ?? {}
              onChoice(row, value === 'each' ? rest : { ...rest, category_id: value || null })
            }}
          >
            {!!row.parts && <option value="each">{t('importEachLine')}</option>}
            <option value="">{t('noCategory')}</option>
            <CategoryOptions categories={tree([...books.categories.values()])} />
        </Select>
      )}
      {(linking || moves) && !leftOut && (
        <>
          {row.targets?.map((target) => (
            <p key={target.operation_id ?? target.position} className="hint">
              {said(target, books, t, i18n.language, row.trade?.name)}
            </p>
          ))}
          {choice?.new ? (
            <Button onPress={() => give(answer(choice, {}))}>{t(linking ? 'importLinkAgain' : 'importTransferAgain')}</Button>
          ) : (
            <Button onPress={() => give(answer(choice, { new: true }))}>{t(linking ? 'importDoNotLink' : 'importNotTransfer')}</Button>
          )}
        </>
      )}
      {doubtful(row) && !leftOut ? (
        <Button onPress={() => give({})}>{t('importDontAdd')}</Button>
      ) : (
        <Button onPress={() => give(answer(choice, leftOut ? {} : { ignore: true }))}>{t(leftOut ? 'importTakeBack' : 'importLeaveOut')}</Button>
      )}
      <Button variant="primary" onPress={onClose}>
        {t('done')}
      </Button>
    </Dialog>
  )
}
