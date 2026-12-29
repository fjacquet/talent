// The parts of the entry form: they show what they are given.
import { ArrowLeftRight, Split } from 'lucide-react'
import type { ComponentProps, ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import type { Operation } from '../api/client'
import type { Account, Category } from '../api/queries'
import { EntryTrade } from '../invest/EntryTrade'
import type { Direction } from '../lib/amountInput'
import type { Queued } from '../offline/queue'
import { ProjectChoice } from '../projects/ProjectChoice'
import type { Unit } from '../schedules/model'
import { units } from '../schedules/RuleFields'
import { Button } from '../ui/Button'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Money } from '../ui/Money'
import { CategoryPicker } from './CategoryPicker'
import type { divide, Flags, Line, Mode } from './entry'
import { AccountRow, BudgetFlags, DateRow, Details } from './fields'
import { PayeeField, type usePayees } from './PayeeField'
import { SplitEditor } from './SplitEditor'

type Way = Direction | 'transfer'

/** Securities or money, on an account that holds securities. */
export function EntryOf({ value: of, onChange: setOf }: { value: 'titles' | 'money'; onChange: (of: 'titles' | 'money') => void }) {
  const { t } = useTranslation()
  return (
    <fieldset>
      <legend className="sr-only">{t('entryOf')}</legend>
      <div className="segments">
        {(['titles', 'money'] as const).map((value) => (
          <label key={value}>
            <input type="radio" name="of" checked={of === value} onChange={() => setOf(value)} />
            <span>{t(value === 'titles' ? 'entryTitles' : 'entryMoney')}</span>
          </label>
        ))}
      </div>
    </fieldset>
  )
}

type TitlesProps = Omit<ComponentProps<typeof EntryTrade>, 'onDone'> & {
  choice: ReactNode
  usable: Account[]
  accountId: string
  chooseAccount: (id: string) => void
  onTraded: () => void
}

/** A movement of securities, in place of the entry of money. */
export function TitlesEntry({ choice, usable, accountId, chooseAccount, account, holding, shared, onTraded }: TitlesProps) {
  const { t } = useTranslation()
  return (
    <div className="entry-form">
      <div className="hero entry-hero">{choice}</div>
      <div className="entry-body">
        <div className="card rows">
          <AccountRow label={t('account')} accounts={usable} value={accountId} onChange={chooseAccount} />
        </div>
        <EntryTrade key={account.id} account={account} holding={holding} shared={shared} onDone={onTraded} />
      </div>
    </div>
  )
}

type HeroProps = {
  /** Above the sense: the choice between securities and money. */
  choice: ReactNode
  side: Operation['transfer']
  initial: Operation | undefined
  entry: Queued | undefined
  offline: boolean
  kind: Way
  onKind: (kind: Way) => void
  amountText: string
  setAmount: (text: string) => void
  locked: boolean | undefined
  refusal: string | undefined
  shown: { amount: string } | undefined
  currency: string
  /** What says, under the total, that the sum may already be there. */
  children: ReactNode
}

/** The head of the form: the sense, the amount with its total, and why it is refused. */
export function AmountHero({ choice, side, initial, entry, offline, kind, onKind, amountText, setAmount, locked, refusal, shown, currency, children }: HeroProps) {
  const { t } = useTranslation()
  return (
    <div className="hero entry-hero">
      {choice}
      {!side && (
        <fieldset>
          <legend className="sr-only">{t('sense')}</legend>
          <div className="segments">
            {(initial || entry ? (['expense', 'income'] as const) : (['expense', 'income', 'transfer'] as const)).map((value) => (
              <label key={value}>
                <input
                  type="radio"
                  name="kind"
                  checked={kind === value}
                  // A transfer cannot wait in the queue.
                  disabled={value === 'transfer' && offline}
                  onChange={() => onKind(value)}
                />
                <span>{value === 'transfer' ? t('transfer') : t(`sense_${value}`)}</span>
              </label>
            ))}
          </div>
        </fieldset>
      )}
      {offline && !side && !entry && <p className="entry-note">{t('transfer')} : {t('needsNetwork')}</p>}
      <label className="sr-only" htmlFor="amount">
        {t(kind === 'transfer' ? 'sentAmount' : 'amount')}
      </label>
      <input
        id="amount"
        className="calc"
        // The system keyboard: no keypad is drawn, and calculations are for those who have the signs.
        inputMode="decimal"
        enterKeyHint="done"
        autoComplete="off"
        autoFocus
        readOnly={locked}
        placeholder={t(kind === 'transfer' ? 'sentAmount' : 'amount')}
        value={amountText}
        aria-invalid={refusal ? true : undefined}
        aria-describedby={refusal ? 'amount-error' : undefined}
        onChange={(event) => setAmount(event.target.value)}
      />
      <output className={shown ? 'entry-total' : 'entry-total none'} htmlFor="amount">
        <Money
          value={shown?.amount ?? '0'}
          currency={currency}
          signed={kind !== 'transfer'}
          emphasis
        />
      </output>
      {children}
      {refusal && (
        <p id="amount-error" className="amount-error" role="alert">
          {refusal}
        </p>
      )}
    </div>
  )
}

type Payees = ReturnType<typeof usePayees>

type WhatProps = {
  side: Operation['transfer']
  direction: Direction
  counterpart: string | undefined
  account: Account | undefined
  payee: string
  setPayee: (payee: string) => void
  known: Payees['known']
  suggestions: Payees['suggestions']
  category: Category | undefined
  setLogoFor: (name: string) => void
  adjustment: boolean
  lines: Line[] | undefined
  setLines: (lines: Line[] | undefined) => void
  ordered: ComponentProps<typeof CategoryPicker>['ordered']
  categoryId: string | null
  setCategory: (id: string | null) => void
  division: ReturnType<typeof divide> | undefined
  mode: Mode
  setMode: (mode: Mode) => void
  categories: Category[]
  amount: ComponentProps<typeof SplitEditor>['total']
  asked: boolean
}

/** What the money is: the other account of a transfer, or the payee with its category or lines. */
export function EntryWhat({
  side, direction, counterpart, account, payee, setPayee, known, suggestions, category, setLogoFor, adjustment,
  lines, setLines, ordered, categoryId, setCategory, division, mode, setMode, categories, amount, asked,
}: WhatProps) {
  const { t } = useTranslation()
  return (
    side ? (
      <p className="card row">
        <ArrowLeftRight aria-hidden="true" />
        <span>
          {t(direction === 'expense' ? 'transferTo' : 'transferFrom', { account: counterpart })}
          <small className="hint"> · {account?.name}</small>
        </span>
      </p>
    ) : (
      <>
        <PayeeField
          label={t(direction === 'expense' ? 'payeeExpense' : 'payeeIncome')}
          value={payee}
          onChange={setPayee}
          known={known}
          suggestions={suggestions}
          look={category}
          onAddLogo={(p) => setLogoFor(p.name)}
        />
        {adjustment && <p className="card">{t('adjustment')}</p>}
        {!lines && !adjustment && <CategoryPicker ordered={ordered} direction={direction} value={categoryId} onChange={setCategory} />}
        {lines && division && (
          <SplitEditor
            lines={lines}
            onChange={setLines}
            mode={mode}
            onMode={setMode}
            division={division}
            categories={categories}
            direction={direction}
            total={amount}
            asked={asked}
            onSingle={() => {
              setCategory(lines[0]?.category ?? null)
              setLines(undefined)
            }}
          />
        )}
      </>
    )
  )
}

type RowsProps = {
  side: Operation['transfer']
  initial: Operation | undefined
  entry: Queued | undefined
  offline: boolean
  usable: Account[]
  accountId: string
  chooseAccount: (id: string) => void
  account: Account | undefined
  lost: boolean
  whyId: string
  bill: boolean | undefined
  dateText: string
  setDateText: (text: string) => void
  opened: string
  asked: boolean
  date: string | null
  lines: Line[] | undefined
  setLines: (lines: Line[]) => void
  setMode: (mode: Mode) => void
  adjustment: boolean
  categoryId: string | null
  marks: Flags
  repeat: Unit | ''
  setRepeat: (unit: Unit | '') => void
}

/** The account, the day, the way to several lines and the repetition. */
export function EntryRows({
  side, initial, entry, offline, usable, accountId, chooseAccount, account, lost, whyId, bill, dateText, setDateText,
  opened, asked, date, lines, setLines, setMode, adjustment, categoryId, marks, repeat, setRepeat,
}: RowsProps) {
  const { t } = useTranslation()
  return (
    <>
      <div className="card rows">
        {!side && <AccountRow label={t('account')} accounts={usable} value={accountId} onChange={chooseAccount} />}
        {lost && (
          <p className="error" role="alert" id={whyId}>
            {t('chooseAccount')}
          </p>
        )}
        {entry && account && account.currency !== entry.input.amount.currency && (
          <p className="hint" role="status">
            {t('currencyChanged', { from: entry.input.amount.currency, to: account.currency })}
          </p>
        )}
        <DateRow label={bill ? t('payOn') : undefined} value={dateText} onChange={setDateText} opened={opened} invalid={asked && !date} />
        {!side && !lines && !adjustment && (
          <button
            type="button"
            className="row"
            onClick={() => {
              setMode('amounts')
              setLines([
                { category: categoryId, text: '', ...marks },
                { category: null, text: '', ...marks },
              ])
            }}
          >
            <span className="mark">
              <Split aria-hidden="true" />
            </span>
            <span className="row-label">{t('split')}</span> <span className="row-value">{t('oneCategory')}</span>
          </button>
        )}
      </div>
      {!initial && !entry && !offline && <RepeatRow value={repeat} onChange={setRepeat} />}
    </>
  )
}

type MoreProps = {
  note: string
  setNote: (note: string) => void
  valueOn: string
  setValueOn: (day: string) => void
  adjustment: boolean
  flagged: Required<Flags> | undefined
  setFlagged: (flags: Required<Flags>) => void
  marks: Flags
  /** Undefined for a change: the page of the operation has it. */
  project: string | undefined
  setProject: (id: string) => void
  currency: string
}

/** What « Plus » holds: the note, the value date, the project and what the budget does with it. */
export function EntryMore({ note, setNote, valueOn, setValueOn, adjustment, flagged, setFlagged, marks, project, setProject, currency }: MoreProps) {
  const { t } = useTranslation()
  return (
    <Details>
      <label className="field">
        <span>{t('note')}</span>
        <input value={note} maxLength={2000} autoComplete="off" onChange={(event) => setNote(event.target.value)} />
      </label>
      <label className="field">
        <span>{t('valueDate')}</span>
        <input type="date" value={valueOn} onChange={(event) => setValueOn(event.target.value)} />
      </label>
      {project !== undefined && <ProjectChoice value={project} currency={currency} onChange={setProject} />}
      {!adjustment && (
        <BudgetFlags
          excluded={flagged?.excluded ?? !!marks.excluded}
          shift={flagged?.budget_shift ?? marks.budget_shift ?? 0}
          onChange={setFlagged}
        />
      )}
    </Details>
  )
}

type SaveProps = {
  reused: boolean
  /** The operation that was saved the first time. */
  savedId: string
  error: unknown
  lonely: boolean
  lost: boolean
  blocked: boolean
  pending: boolean
  whyId: string
  label: string
}

/** The foot of the form: what went wrong and the save button. */
export function SaveBar({ reused, savedId, error, lonely, lost, blocked, pending, whyId, label }: SaveProps) {
  const { t } = useTranslation()
  return (
    <div className="entry-save">
      {reused ? (
        <p className="error" role="alert">
          <span>{t('firstSaved')}</span>
          <Link to={`/operations/${savedId}/edit`}>{t('seeSaved')}</Link>
        </p>
      ) : (
        <ErrorMessage error={error} />
      )}
      {lonely && (
        <p className="hint" id={whyId}>
          {t('twoAccounts')}
        </p>
      )}
      <Button variant="primary" type="submit" isPending={pending} isDisabled={blocked || lonely || lost} aria-describedby={lonely || lost ? whyId : undefined}>
        {label}
      </Button>
    </div>
  )
}

export function RepeatRow({ value, onChange }: { value: Unit | ''; onChange: (unit: Unit | '') => void }) {
  const { t } = useTranslation()
  return (
    <label className="card field">
      <span>{t('repeatField')}</span>
      <select value={value} onChange={(event) => onChange(event.target.value as Unit | '')}>
        <option value="">{t('repeatNever')}</option>
        {units.map((unit) => (
          <option key={unit} value={unit}>
            {t(`rhythm_${unit}`, { count: 1 })}
          </option>
        ))}
      </select>
    </label>
  )
}
