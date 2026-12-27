// The extent is said before: how many operations, on how many accounts.
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, ApiError, type Operation } from '../api/client'
import { useBooks } from '../api/queries'
import { useSession } from '../auth/session'
import { Button } from '../ui/Button'
import { Confirm } from '../ui/Confirm'
import { Dialog } from '../ui/Dialog'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'

export function DeleteDialog({ operation, onClose, onDeleted }: { operation: Operation; onClose: () => void; onDeleted: (count: number) => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const { books } = useBooks(space.id)
  const path = { space: space.id, id: operation.id }
  const extent = useQuery({
    queryKey: ['deletion', space.id, operation.id, operation.version],
    gcTime: 0,
    queryFn: async () => {
      const { ids } = (await api.GET('/spaces/{space}/operations/{id}/deletion', { params: { path } })).data!
      return Promise.all(
        ids.map(async (id) => (await api.GET('/spaces/{space}/operations/{id}', { params: { path: { space: space.id, id } } })).data!),
      )
    },
  })
  const all = extent.data
  if (!all || !books) {
    return (
      <Dialog title={t('delete')} onClose={onClose}>
        <Pending queries={[extent]} />
        <Button onPress={onClose}>{t('keep')}</Button>
      </Dialog>
    )
  }
  const operations = t('nOperations', { count: all.length, formatted: all.length })
  const accounts = t('nAccounts', { count: new Set(all.map((o) => o.account_id)).size })
  return (
    <Confirm
      title={t('deleteScope', { operations, accounts })}
      confirm={t('deleteOperations', { operations })}
      keep={t('keep')}
      onClose={onClose}
      onConfirm={async () => {
        try {
          await api.DELETE('/spaces/{space}/operations/{id}', { params: { path }, body: { version: operation.version } })
        } catch (error) {
          if (!(error instanceof ApiError)) throw error
          if (error.current) throw new ApiError(409, 'changed_meanwhile')
          // Already gone: what was wanted.
          if (error.status !== 410) throw error
        }
        onDeleted(all.length)
      }}
    >
      <ul className="list restores">
        {all.map((o) => (
          <li key={o.id}>
            <span>{books.accounts.get(o.account_id)?.name}</span>
            <Money value={o.amount.amount} currency={o.amount.currency} signed />
          </li>
        ))}
      </ul>
      {all.length === 1 && operation.transfer?.state === 'complete' && (
        <p>{t(operation.transfer.counterpart === 'not_shared' ? 'deleteKeepsHidden' : 'deleteKeeps')}</p>
      )}
      <p className="hint">{t('deleteTrace')}</p>
    </Confirm>
  )
}
