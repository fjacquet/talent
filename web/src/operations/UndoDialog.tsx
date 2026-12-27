// « Défaire » : what will come back is shown before anything is written.
import { useQuery } from '@tanstack/react-query'
import { createContext, useContext, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { api, type Operation } from '../api/client'
import { useBooks, useRefresh } from '../api/queries'
import { useSession } from '../auth/session'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { writtenDate } from './fields'
import { dayOf } from './OperationRow'

const Context = createContext<() => void>(() => {})

/** Opens the preview of the last action. */
export const useUndo = () => useContext(Context)

export function UndoProvider({ children }: { children: ReactNode }) {
  const [open, setOpen] = useState(false)
  return (
    <Context.Provider value={() => setOpen(true)}>
      {children}
      {open && <UndoDialog onClose={() => setOpen(false)} />}
    </Context.Provider>
  )
}

function UndoDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const { books, queries } = useBooks(space.id)
  const refresh = useRefresh()
  const toast = useToast()
  const { busy, error, run } = useAction()
  const params = { path: { space: space.id } }
  const preview = useQuery({
    queryKey: ['undo', space.id],
    queryFn: async () => (await api.GET('/spaces/{space}/undo', { params })).data!,
    gcTime: 0,
    refetchOnWindowFocus: false,
  })
  const p = preview.data
  const account = (id: string) => books?.accounts.get(id)?.name ?? t('notShared')
  const name = (o: Operation) =>
    o.payee ??
    // A past version does not say what transfer it was a side of.
    (o.splits.some((s) => s.kind === 'transfer') ? t('transfer') : (books?.categories.get(o.splits[0]?.category_id ?? '')?.name ?? t('noCategory')))
  const restored = p?.restores?.find((o) => o.id === p.operation?.id)

  async function undo() {
    try {
      await api.POST('/spaces/{space}/undo', { params, body: { action_ref: p!.action_ref! } })
    } catch (failure) {
      // Something changed since the preview: show what holds now.
      await preview.refetch()
      throw failure
    }
    onClose()
    toast({ message: t('undone') })
    await refresh()
  }

  return (
    <Dialog title={t('undoTitle')} onClose={onClose}>
      {!p || !books ? (
        <Pending queries={[preview, ...queries]} />
      ) : !p.operation ? (
        <p>{t('undo_nothing')}</p>
      ) : (
        <>
          <p>
            {t([`undoAction_${p.action}`, 'undoAction_update'])} : {p.operation.payee ?? (restored ? name(restored) : t('operation'))},{' '}
            <Money value={p.operation.amount.amount} currency={p.operation.amount.currency} signed />, {writtenDate(p.operation.date)},{' '}
            {account(p.operation.account_id)}
          </p>
          {!p.possible ? (
            <p className="error">{t([`undo_${p.reason}`, 'error_undo_blocked'])}</p>
          ) : !p.restores?.length ? (
            <p>{t('undoRemoves')}</p>
          ) : (
            <>
              <h3>{t('afterUndo')}</h3>
              <ul className="list restores">
                {p.restores.map((o) => (
                  <li key={o.id}>
                    <span>
                      {name(o)}
                      <small className="hint">{[writtenDate(dayOf(o)), account(o.account_id), t(`status_${o.status}`)].join(' · ')}</small>
                    </span>
                    <Money value={o.amount.amount} currency={o.amount.currency} signed />
                  </li>
                ))}
              </ul>
            </>
          )}
        </>
      )}
      <ErrorMessage error={error} />
      {p?.possible && (
        <Button variant="primary" isPending={busy} onPress={() => run(undo)}>
          {t('undo')}
        </Button>
      )}
      <Button variant="link" onPress={onClose}>
        {t('close')}
      </Button>
    </Dialog>
  )
}
