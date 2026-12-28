// The operations of a statement as shown, and their ticking: the same under and from 900 px.
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import type { useBooks } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { fold } from '../lib/fold'
import { formatMoney } from '../money/money'
import { writtenDate } from '../operations/fields'
import { dayOf, operationTitle } from '../operations/OperationRow'

export type View = components['schemas']['StatementView']
export type Books = NonNullable<ReturnType<typeof useBooks>['books']>

export function useItems(view: View, books: Books, queryKey: string[]) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const queries = useQueryClient()
  const [search, setSearch] = useState('')
  // The box answers at once; the figures wait for the server, which alone adds up.
  const [chosen, setChosen] = useState<Record<string, boolean>>({})
  const tick = useMutation({
    // One at a time, in the order of the taps.
    scope: { id: view.id },
    mutationFn: async (body: { operation_ids: string[]; ticked: boolean }) => {
      await queries.cancelQueries({ queryKey })
      const params = { path: { space: space.id, id: view.id } }
      return (await api.PUT('/spaces/{space}/statements/{id}/ticks', { params, body })).data!
    },
    onSuccess: (data) => queries.setQueryData(queryKey, data),
    onError: () => queries.invalidateQueries({ queryKey }),
    onSettled: () => {
      if (queries.isMutating() === 1) setChosen({})
    },
  })
  const mark = (id: string, ticked: boolean) => {
    setChosen((c) => ({ ...c, [id]: ticked }))
    tick.mutate({ operation_ids: [id], ticked })
  }

  const rows = view.items.map((item) => {
    const o = item.operation
    const title = operationTitle(o, books.accounts, books.categories, t)
    const amount = formatMoney(o.amount, i18n.language).replace('-', '−')
    const ticked = chosen[o.id] ?? item.ticked
    const sub = [writtenDate(dayOf(o)), item.partial && t('statementPartial'), !ticked && t('statementNotOn')].filter(Boolean).join(' · ')
    return { ...item, ticked, title, amount, sub, found: fold(`${title} ${o.note ?? ''} ${amount} ${o.amount.amount} ${writtenDate(dayOf(o))}`) }
  })
  const shown = rows.filter((r) => r.found.includes(fold(search.trim())))
  const ticked = rows.filter((r) => r.ticked).length
  return { rows, shown, ticked, search, setSearch, tick, mark }
}
