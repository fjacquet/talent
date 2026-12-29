// What the entry form works out from what it is given and from what is typed.
import type { TFunction } from 'i18next'
import { amountError } from '../accounts/fields'
import type { Operation } from '../api/client'
import type { Account, Category } from '../api/queries'
import type { Direction, parseAmountInput } from '../lib/amountInput'
import { belongs } from './CategoryPicker'
import { flags, negate, refunds, type divide, type Flags, type Line, type SplitInput } from './entry'
import { typed } from './fields'
import type { usePayees } from './PayeeField'
import type { Sides } from './transferSides'

type Side = Operation['transfer']
type Payees = ReturnType<typeof usePayees>

/** What the amount field starts with: nothing when what a debt asks cannot be what is sent. */
export function startAmount(elsewhere: boolean, emptied: Account | undefined, sides: Sides | undefined, source: Operation | undefined, language: string) {
  const amount = elsewhere ? undefined : (emptied?.balance?.amount ?? sides?.out.amount.amount ?? source?.amount?.amount)
  return amount ? typed(amount.replace('-', ''), language) : ''
}

/** The lines the form starts with; none when the operation has a single one. */
export function startLines(source: Operation | undefined, side: Side, language: string): Line[] | undefined {
  if (!source || side || source.splits.length < 2) return undefined
  const sign = source.amount.amount.startsWith('-') ? -1 : 1
  return source.splits.map((s) => ({
    kind: s.kind === 'adjustment' ? 'adjustment' : 'category',
    category: s.category_id ?? null,
    // Written like the operation itself: without its sign.
    text: typed((sign < 0 ? negate(s.amount) : s.amount).amount, language),
    refund: s.refund,
    note: s.note,
    ...flags(s),
  }))
}

/** The account the entry goes to: the chosen one, else the payee's, the last used one, or one that is not a loan. */
export function accountToUse(lost: boolean, chosenAccount: string | undefined, proposed: string | undefined, stored: string | null, usable: Account[]) {
  return lost
    ? ''
    : (chosenAccount ?? proposed ?? (usable.some((a) => a.id === stored) ? stored! : ((usable.find((a) => a.type !== 'loan') ?? usable[0])?.id ?? '')))
}

/** The category of the single line: the chosen one, else what the payee proposes. */
export function categoryToUse(
  categories: Category[],
  known: Payees['known'],
  guess: Payees['guess'],
  chosen: { id: string | null; way: Direction } | undefined,
  direction: Direction,
) {
  const fits = (c?: Category) => !!c && (belongs(c, direction) || (direction === 'income' && !!known?.refund))
  const guessed = categories.find((c) => c.id === guess?.[direction])
  // What was last chosen for this payee comes before what the files say of it.
  const last = categories.find((c) => c.id === known?.category_id)
  const proposal = fits(last) ? last : guessed && (belongs(guessed, direction) || direction === 'income') ? guessed : undefined
  const picked = categories.find((c) => c.id === chosen?.id)
  // One of the other sense waits for its direction to come back; chosen in this one, it is a refund.
  const categoryId = chosen
    ? !picked || belongs(picked, direction) || chosen.way === direction
      ? chosen.id
      : null
    : (proposal?.id ?? null)
  return categoryId
}

type Typed = {
  /** The operation changed, or the one copied. */
  source: Operation | undefined
  side: Side
  amount: Parameters<typeof divide>[2]
  date: string | null
  account: Account | undefined
  division: ReturnType<typeof divide> | undefined
  direction: Direction
  startWay: Direction
  categoryId: string | null
  senses: Parameters<typeof refunds>[2]
  marks: ReturnType<typeof flags>
  flagged: Required<Flags> | undefined
  valueOn: string
  payee: string
  note: string
}

/** What would be written, when all of it can be read. */
export function entryBody({ source, side, amount, date, account, division, direction, startWay, categoryId, senses, marks, flagged, valueOn, payee, note }: Typed) {
  if (!amount || !date || !account) return undefined
  const before = source?.splits
  let splits: SplitInput[] | undefined
  if (side) {
    if (before!.length === 1) splits = [{ kind: 'transfer', amount }]
  } else if (division) {
    splits = division.splits
    if (!splits) return undefined
  } else {
    // A note on the only line, a refund already marked and what adjusts a balance stay with it.
    const only = before?.length === 1 ? before[0] : undefined
    const kept = only && direction === startWay && (only.category_id ?? null) === categoryId ? only.refund : undefined
    splits = [
      {
        ...(only?.kind === 'adjustment' ? { kind: 'adjustment' as const } : { category_id: categoryId }),
        amount,
        refund: refunds({ category: categoryId, text: '', refund: kept }, direction, senses),
        ...(only?.note && { note: only.note }),
        ...flags(only ?? marks),
      },
    ]
  }
  // Set for the whole operation: its category lines take it.
  if (flagged) splits = splits?.map((s) => (s.kind === 'transfer' || s.kind === 'adjustment' ? s : { ...s, ...flagged }))
  return { account_id: account.id, amount, operated_on: date, value_on: valueOn || null, payee: payee.trim(), note, ...(splits && { splits }) }
}

/** What the form says of the amount typed; `transferError` is what the transfer side says. */
export function amountRefusal(
  t: TFunction,
  transfer: boolean,
  transferError: string | undefined,
  typing: boolean,
  asked: boolean,
  parsed: ReturnType<typeof parseAmountInput>,
  amountText: string,
  currency: string,
) {
  return transfer
    ? typing && !asked
      ? undefined
      : transferError
    : 'error' in parsed && (asked || (amountText.trim() && !typing))
      ? !amountText.trim()
        ? t('amountRequired')
        : parsed.error === 'minus'
          ? t('amountSign')
          : amountError(t, parsed.error, amountText, currency)
      : undefined
}
