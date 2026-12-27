// Correcting a transfer: its other side, what the two may hold, and how both are written at once.
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, type Operation } from '../api/client'
import { same } from '../api/conflict'
import type { Account, Category } from '../api/queries'
import { useSession } from '../auth/session'
import { add, formatMoney, type Money } from '../money/money'
import { canEdit } from './actions'
import type { Target } from './ConflictDialog'
import { negate } from './entry'
import { writtenDate } from './fields'
import { useChangedBy } from './useOperationConflict'

/** `own` is the side that the person opened. */
export type Sides = { out: Operation; in: Operation; own: string }

/** Why the amounts of a complete transfer cannot be corrected. */
export type Why = 'hidden' | 'verified'

const verified = (o: Operation) => o.status === 'cleared' || o.status === 'locked'

// The API has no reading of a transfer: its other side is looked for in the operations of its account,
// first on the same day, as a transfer is entered, then all of them, as linked ones may differ.
async function otherSide(space: string, o: Operation) {
  const date = (o.operated_on ?? o.booked_on)!
  for (const range of [{ from: date, to: date }, {}]) {
    let cursor: string | undefined
    do {
      const query = { account: o.transfer!.counterpart, ...range, ...(cursor && { cursor }), limit: 500 }
      const { data } = await api.GET('/spaces/{space}/operations', { params: { path: { space }, query } })
      const found = data!.operations.find((other) => other.id !== o.id && other.state !== 'cancelled' && other.transfer?.id === o.transfer!.id)
      if (found) return found
      cursor = data!.next_cursor
    } while (cursor)
  }
  return null
}

export function useSides(initial: Operation | undefined, accounts: Account[] | undefined) {
  const { space } = useSession()
  const complete = initial?.transfer?.state === 'complete'
  // Decided once: a right that changes under an open form must not take the form away.
  const [reach, setReach] = useState<boolean>()
  if (reach === undefined && accounts) setReach(complete && canEdit(accounts.find((a) => a.id === initial!.transfer!.counterpart)))
  const reachable = !!reach
  const query = useQuery({
    queryKey: ['side', space.id, initial?.id, initial?.version],
    queryFn: () => otherSide(space.id, initial!),
    enabled: reachable,
    gcTime: 0,
    staleTime: Infinity,
  })
  const other = query.data
  const why: Why | undefined = !complete || !accounts ? undefined : !reachable || !other ? 'hidden' : verified(initial!) || verified(other) ? 'verified' : undefined
  const sides: Sides | undefined =
    !reachable || !other || why
      ? undefined
      : initial!.amount.amount.startsWith('-')
        ? { out: initial!, in: other, own: initial!.id }
        : { out: other, in: initial!, own: initial!.id }
  return { sides, why, pending: (complete && reach === undefined) || (reachable && query.data === undefined), queries: reachable ? [query] : [] }
}

export type TransferValues = {
  /** Positive, the fee included. */
  sent: Money
  received: Money
  fee: Money | null
  fee_category_id: string | null
  date: string
  note: string
  received_note: string
}

const feeLines = (out: Operation) => out.splits.filter((s) => s.kind !== 'transfer')

export function feeOf(out: Operation): Money | null {
  const lines = feeLines(out)
  return lines.length ? negate(lines.map((l) => l.amount).reduce(add)) : null
}

export const transferValues = (sides: Sides): TransferValues => {
  const own = sides.own === sides.out.id ? sides.out : sides.in
  return {
    sent: negate(sides.out.amount),
    received: sides.in.splits.find((s) => s.kind === 'transfer')?.amount ?? sides.in.amount,
    fee: feeOf(sides.out),
    fee_category_id: feeLines(sides.out).find((s) => s.category_id)?.category_id ?? null,
    date: (own.operated_on ?? own.booked_on)!,
    note: sides.out.note ?? '',
    received_note: sides.in.note ?? '',
  }
}

export const groupsOf: { key: string; label: string; parts: (keyof TransferValues)[] }[] = [
  { key: 'amounts', label: 'amounts', parts: ['sent', 'received', 'fee', 'fee_category_id'] },
  { key: 'date', label: 'date', parts: ['date'] },
  { key: 'note', label: 'noteFrom', parts: ['note'] },
  { key: 'receivedNote', label: 'noteTo', parts: ['received_note'] },
]

const money = (m: Money | null) => String(same('amount', m))

export function useTransferTarget({
  sides,
  categories,
  done,
}: {
  sides?: Sides
  categories: Category[]
  done: (saved: Operation) => void
}): Target<Sides, TransferValues> {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const who = useChangedBy(space.id, sides?.own)
  const own = (s: Sides) => (s.own === s.out.id ? s.out : s.in)
  const canon = (key: string, v: TransferValues) =>
    key === 'amounts'
      ? [money(v.sent), money(v.received), money(v.fee), v.fee_category_id ?? ''].join(' ')
      : String(v[groupsOf.find((g) => g.key === key)!.parts[0]])

  return {
    groups: groupsOf.map((g) => ({ ...g, label: t(g.label) })),
    values: transferValues,
    canon,
    show(key, v) {
      if (key === 'date') return writtenDate(v.date)
      if (key === 'note') return v.note || t('nothing')
      if (key === 'receivedNote') return v.received_note || t('nothing')
      const said = (m: Money) => formatMoney(m, i18n.language)
      return [
        `${t('sentShort')} ${said(v.sent)}`,
        `${t('receivedShort')} ${said(v.received)}`,
        v.fee && `${t('fee')} ${said(v.fee)} (${categories.find((c) => c.id === v.fee_category_id)?.name ?? t('noCategory')})`,
      ]
        .filter(Boolean)
        .join(' · ')
    },
    async send(on, mine, keys) {
      const theirs = transferValues(on)
      // Sent again, the fee would write its line anew.
      const feeChanged = money(mine.fee) !== money(theirs.fee) || mine.fee_category_id !== theirs.fee_category_id
      const { data } = await api.PATCH('/spaces/{space}/transfers/{id}', {
        params: { path: { space: space.id, id: on.out.transfer!.id } },
        body: {
          out_version: on.out.version,
          in_version: on.in.version,
          ...(keys.includes('amounts') && {
            sent: mine.sent,
            received: mine.received,
            ...(feeChanged && { fee: mine.fee, ...(mine.fee && { fee_category_id: mine.fee_category_id }) }),
          }),
          ...(keys.includes('date') && { date: mine.date }),
          ...(keys.includes('note') && { note: mine.note }),
          ...(keys.includes('receivedNote') && { received_note: mine.received_note }),
        },
      })
      return data!.operations.find((o) => o.id === on.own)!
    },
    async fetch() {
      const get = async (id: string) => (await api.GET('/spaces/{space}/operations/{id}', { params: { path: { space: space.id, id } } })).data!
      const [out, into] = await Promise.all([get(sides!.out.id), get(sides!.in.id)])
      return { out, in: into, own: sides!.own }
    },
    own,
    who,
    done,
  }
}
