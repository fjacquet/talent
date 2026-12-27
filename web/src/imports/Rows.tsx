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
import { answer, answered, choiceValue, fromValue, type Choice, type Row, type Target } from './model'
import { Select } from './Select'

export type Books = { accounts: Map<string, Account>; categories: Map<string, Category> }
export type Pages = { data?: { pages: { rows: Row[] }[] }; hasNextPage: boolean; isFetchingNextPage: boolean; error: unknown; fetchNextPage: () => unknown }

const signed = (m: Amount, language: string) =>
  (m.amount.startsWith('-') ? '−' : '+') + formatMoney({ ...m, amount: m.amount.replace('-', '') }, language)

export const rowDay = (r: Row) => r.operated_on || r.booked_on || ''

function dayWords(day: string, language: string) {
  const year = day.slice(0, 4) === today().slice(0, 4) ? undefined : ('numeric' as const)
  return dateText(day, language, { day: 'numeric', month: 'long', year })
}

const titleOf = (r: Row, t: TFunction) => r.payee || r.text || t(r.decision === 'rejected' ? 'importRejectedRow' : 'importNoLabel')

/** One target of a doubt, said as a sentence. */
function said(target: Target, books: Books, t: TFunction, language: string) {
  const values = {
    date: target.date ? dayWords(target.date, language) : '',
    name: target.payee || books.categories.get(target.category_id ?? '')?.name || t('noCategory'),
    amount: signed(target.amount, language),
    account: books.accounts.get(target.account_id ?? '')?.name ?? t('notShared'),
  }
  if (target.kind === 'link') return t('importTargetLink', values)
  return t(target.operation_id ? 'importTargetTransfer' : 'importTargetPair', values)
}

export function Doubt({ row, books, taken, onChoice }: { row: Row; books: Books; taken: Set<string>; onChoice: (row: Row, choice: Choice, byArrow: boolean) => void }) {
  const { t, i18n } = useTranslation()
  const [arrow, setArrow] = useState(false)
  const targets = row.targets ?? []
  const transfer = row.reason === 'same_amount' || row.reason === 'several_halves'
  const chosen = choiceValue(row.choice)
  const options = [
    ...targets.map((target) => [`${target.kind}:${target.operation_id}`, said(target, books, t, i18n.language), target.operation_id!] as const),
    [
      'new',
      t(
        row.reason === 'other_source'
          ? 'importAddAnyway'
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
  const question = transfer ? 'importAskTransfer' : row.reason === 'other_source' ? 'importAskOther' : 'importAskSame'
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
          <small className="hint">{[rowDay(row) && dayWords(rowDay(row), i18n.language), row.text !== titleOf(row, t) && row.text].filter(Boolean).join(' · ')}</small>
        </span>
        {row.amount && <Money value={row.amount.amount} currency={row.amount.currency} signed />}
      </div>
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

function RowItem({ row, books, onOpen }: { row: Row; books: Books; onOpen: (row: Row) => void }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const { choice, decision } = row
  const open = decision === 'new' || decision === 'link' || decision === 'check'
  const category = books.categories.get(row.category_id ?? '')
  const target = decision === 'new' && !choice?.new ? row.targets?.find((x) => x.kind === 'transfer') : undefined
  const leftOut = !!choice?.ignore
  let tag = ''
  if (leftOut) tag = t('importTagLeftOut')
  else if (choice?.link || (decision === 'link' && !choice?.new)) tag = t('importTagLinked')
  else if (choice?.transfer || target) {
    const other = choice?.transfer ? row.targets?.find((x) => x.operation_id === choice.transfer) : target
    tag = t('importTagTransfer', { account: books.accounts.get(other?.account_id ?? '')?.name ?? t('notShared') })
  } else if (decision === 'known') tag = t('importTagKnown')
  else if (decision === 'ignored') tag = t([`importIgnored_${row.reason}`, 'importIgnored_other'])
  else if (decision === 'rejected') tag = t([`importRejected_${row.reason}`, 'importRejected_row'])

  const content = (
    <>
      {target || choice?.transfer ? (
        <span className="disc disc-slate" aria-hidden="true">
          <ArrowLeftRight />
        </span>
      ) : (
        <Disc name={titleOf(row, t)} logo={logoUrl(space.id, row.logo)} icon={category?.icon ?? (open && !row.payee ? 'tag' : undefined)} color={category?.color} />
      )}
      <span className="who">{titleOf(row, t)}</span>
      <span className="amount">
        {row.amount && (leftOut ? <s><Money value={row.amount.amount} currency={row.amount.currency} signed /></s> : <Money value={row.amount.amount} currency={row.amount.currency} signed />)}
      </span>
      <span className="sub">
        {open && !target && !choice?.transfer && <span>{category?.name ?? t('noCategory')}</span>}
        {tag && <span className="tag">{tag}</span>}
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
                      <RowItem key={r.position} row={r} books={books} onOpen={(r) => setOpened(r.position)} />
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
  const [category, setCategory] = useState(row.category_id ?? '')
  const { choice } = row
  const leftOut = !!choice?.ignore
  const joins = row.decision === 'link' || (row.decision === 'new' && !!row.targets?.some((x) => x.kind === 'transfer'))
  const give = (next: Choice) => {
    onChoice(row, next)
    onClose()
  }
  useEffect(() => setCategory(row.category_id ?? ''), [row.category_id])
  return (
    <Dialog title={titleOf(row, t)} onClose={onClose}>
      <p>
        {rowDay(row) && `${dayWords(rowDay(row), i18n.language)} · `}
        {row.amount && <Money value={row.amount.amount} currency={row.amount.currency} signed />}
      </p>
      {row.text && row.text !== titleOf(row, t) && <p className="hint bank-text">{row.text}</p>}
      {!leftOut && (
        <Select
          label={t('category')}
            value={category}
            onChange={(event) => {
              setCategory(event.target.value)
              onChoice(row, { ...choice, category_id: event.target.value || null })
            }}
          >
            <option value="">{t('noCategory')}</option>
            {tree([...books.categories.values()]).map((c) => (
              <option key={c.id} value={c.id}>
                {c.parent_id ? `\u2003${c.name}` : c.name}
              </option>
            ))}
        </Select>
      )}
      {joins && !leftOut && (
        <>
          {row.targets?.map((target) => (
            <p key={target.operation_id ?? target.position} className="hint">
              {said(target, books, t, i18n.language)}
            </p>
          ))}
          {choice?.new ? (
            <Button onPress={() => give(answer(choice, {}))}>{t(row.decision === 'link' ? 'importLinkAgain' : 'importTransferAgain')}</Button>
          ) : (
            <Button onPress={() => give(answer(choice, { new: true }))}>{t(row.decision === 'link' ? 'importDoNotLink' : 'importNotTransfer')}</Button>
          )}
        </>
      )}
      <Button onPress={() => give(answer(choice, leftOut ? {} : { ignore: true }))}>{t(leftOut ? 'importTakeBack' : 'importLeaveOut')}</Button>
      <Button variant="primary" onPress={onClose}>
        {t('done')}
      </Button>
    </Dialog>
  )
}
