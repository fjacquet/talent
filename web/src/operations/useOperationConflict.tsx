// The conflict of one operation: what its fields are called, and how they are written again.
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, type Operation } from '../api/client'
import { same, type Wanted } from '../api/conflict'
import type { Account, Category } from '../api/queries'
import type { paths } from '../api/schema'
import { flags } from './entry'
import { useSession } from '../auth/session'
import { newId } from '../lib/newId'
import { formatMoney } from '../money/money'
import { useConflict, type Saved } from './ConflictDialog'
import { transition } from './actions'
import { writtenDate } from './fields'

type NewOperation = paths['/spaces/{space}/operations']['post']['requestBody']['content']['application/json']

export type Values = Required<Omit<Wanted, 'state' | 'cleared' | 'original' | 'project_id'>>

export const valuesOf = (o: Operation): Values => ({
  account_id: o.account_id,
  amount: o.amount,
  // A trade line is never sent back: the server refuses to change its operation here.
  splits: o.splits.map((s) => ({ kind: s.kind as Exclude<typeof s.kind, 'trade'>, category_id: s.category_id ?? null, amount: s.amount, refund: s.refund, note: s.note, ...flags(s) })),
  operated_on: o.operated_on ?? null,
  booked_on: o.booked_on ?? null,
  value_on: o.value_on ?? null,
  payee: o.payee ?? '',
  note: o.note ?? '',
})

/** The name of whoever last changed an operation, when it is somebody else. */
export function useChangedBy(space: string) {
  const { me } = useSession()
  return async (id: string) => {
    const { data } = await api.GET('/spaces/{space}/operations/{id}/history', { params: { path: { space, id } } })
    const author = data!.history[0]?.author
    return author === me.name ? undefined : author
  }
}

export function useOperationConflict({
  initial,
  accounts,
  categories,
  wanted,
  done,
}: {
  initial?: Operation
  accounts: Account[]
  categories: Category[]
  /** The whole operation as the form has it now. */
  wanted: () => Omit<NewOperation, 'id'> | undefined
  done: (saved: Saved) => void
}) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const changedBy = useChangedBy(space.id)
  const [newOne] = useState(newId)
  const path = { space: space.id, id: initial?.id ?? '' }
  const side = !!initial?.transfer
  const written = (text?: string | null) => text || t('nothing')
  const dated = (date?: string | null) => (date ? writtenDate(date) : t('nothing'))
  const groups: { key: string; label: string; parts: (keyof Values)[] }[] = [
    { key: 'account', label: t('account'), parts: ['account_id'] },
    { key: 'amount', label: t(side ? 'amount' : 'amountAndCategory'), parts: ['amount', 'splits'] },
    { key: 'date', label: t('date'), parts: ['operated_on'] },
    { key: 'valueDate', label: t('valueDate'), parts: ['value_on'] },
    ...(side ? [] : [{ key: 'payee', label: t('payee'), parts: ['payee' as const] }]),
    { key: 'note', label: t('note'), parts: ['note'] },
  ]
  const partsOf = (key: string) => groups.find((g) => g.key === key)!.parts

  return useConflict<Operation, Values>({
    groups,
    values: valuesOf,
    canon: (key, v) => partsOf(key).map((part) => String(same(part, v[part]))).join(' '),
    show(key, v) {
      if (key === 'account') return accounts.find((a) => a.id === v.account_id)?.name ?? t('notShared')
      if (key === 'date') return dated(v.operated_on)
      if (key === 'valueDate') return dated(v.value_on)
      if (key === 'payee') return written(v.payee)
      if (key === 'note') return written(v.note)
      const lines = (v.splits ?? []).filter((s) => (s.kind ?? 'category') === 'category')
      const name = (id?: string | null) => categories.find((c) => c.id === id)?.name ?? t('noCategory')
      const amount = (m: Values['amount']) => formatMoney(m, i18n.language).replace('-', '−')
      const parts = lines.length > 1 ? lines.map((l) => `${name(l.category_id)} ${amount(l.amount)}`) : side ? [] : lines.map((l) => name(l.category_id))
      return [amount(v.amount), parts.join(', ')].filter(Boolean).join(' · ')
    },
    async send(on, mine, keys) {
      const body = Object.fromEntries(keys.flatMap(partsOf).map((part) => [part, mine[part]]))
      return (await api.PATCH('/spaces/{space}/operations/{id}', { params: { path }, body: { ...body, version: on.version } })).data!
    },
    fetch: async (failure) => failure.current!,
    own: (o) => o,
    who: () => changedBy(initial!.id),
    recreate: side
      ? undefined
      : async () => {
          // What the form does not hold is taken from what was opened. A printed rate and a
          // statement cannot be entered, and « prévue » follows the date.
          const { booked_on, original, state, status } = initial!
          const body = { id: newOne, ...wanted()!, ...(booked_on && { booked_on }), ...(original && { original }) }
          const { data } = await api.POST('/spaces/{space}/operations', { params: { path: { space: space.id } }, body })
          if (state === 'cancelled' && data!.state !== 'cancelled') await transition(space.id, data!, 'cancel')
          if (status === 'cleared' && data!.status === 'entered') await transition(space.id, data!, 'clear')
          return data!
        },
    done,
  })
}
