// « Défaire » : what will come back is shown before anything is written.
import { useQuery } from '@tanstack/react-query'
import { createContext, useContext, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError, type Operation } from '../api/client'
import { useBooks, useRefresh } from '../api/queries'
import { useSession } from '../auth/session'
import { short } from '../i18n'
import { useOffline } from '../offline/Offline'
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
  const offline = useOffline()
  const toast = useToast()
  const { t } = useTranslation()
  // From a toast or the Z key too.
  const ask = () => (offline ? toast({ message: t('needsNetwork') }) : setOpen(true))
  return (
    <Context.Provider value={ask}>
      {children}
      {open && <UndoDialog onClose={() => setOpen(false)} />}
    </Context.Provider>
  )
}

function UndoDialog({ onClose }: { onClose: () => void }) {
  const { t, i18n } = useTranslation()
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
  })
  // What was shown is what gets undone. After a lost answer the preview would name the action before,
  // and a second press would take back two: the same one is sent again, and changes nothing.
  const [p, show] = useState<typeof preview.data>(undefined)
  // Not what an earlier opening left in the cache: that action may be undone already.
  if (!p && preview.isFetchedAfterMount && preview.data) show(preview.data)
  // The preview does not tell the two sides of an entered transfer apart from one operation.
  const entered = useQuery({
    queryKey: ['undo', space.id, p?.operation?.id],
    queryFn: async () => (await api.GET('/spaces/{space}/operations/{id}', { params: { path: { space: space.id, id: p!.operation!.id } } })).data!,
    enabled: p?.action === 'create' && !p.restores?.length,
    gcTime: 0,
  })
  const pair = entered.data?.transfer?.state === 'complete'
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
      // Refused because something changed since the preview: show what holds now.
      if (failure instanceof ApiError && (failure.code === 'undo_outdated' || failure.code === 'undo_blocked')) {
        show((await preview.refetch()).data)
      }
      throw failure
    }
    onClose()
    toast({ message: t('undone') })
    await refresh()
  }

  function close() {
    onClose()
    // It may have been done, its answer lost.
    if (error) void refresh()
  }

  return (
    <Dialog title={t('undoTitle')} onClose={close}>
      {!p || !books ? (
        <>
          {/* Trying the undo of a large import takes the server a while. */}
          <p className="hint">{t('undoLooking')}</p>
          <Pending queries={[preview, ...queries]} />
        </>
      ) : p.import ? (
        // The whole file goes, whatever one operation of it looks like.
        <>
          <p>{t('undoImport', { file: p.import.file_name, count: p.import.operations })}</p>
          {!p.possible && <p className="error">{t([`undo_${p.reason}`, 'error_undo_blocked'])}</p>}
        </>
      ) : p.merge ? (
        <>
          <p>
            {t(`undoMerge_${p.merge.kind}`, {
              from: p.merge.from_names?.[short(i18n.language)] ?? p.merge.from,
              into: p.merge.into_names?.[short(i18n.language)] ?? p.merge.into,
            })}
          </p>
          {p.possible ? <p className="hint">{t('undoMergeKept')}</p> : <p className="error">{t('undoMergeChanged')}</p>}
        </>
      ) : p.trade ? (
        <>
          <p>
            {t([`undoAction_${p.action}`, 'undoAction_update'])} : {t(`trade_${p.trade.kind}`)}, {p.trade.name}, {writtenDate(p.trade.day)}
          </p>
          {!p.possible && <p className="error">{t([`undo_${p.reason}`, 'error_undo_blocked'])}</p>}
        </>
      ) : !p.operation && !p.schedule ? (
        <p>{t('undo_nothing')}</p>
      ) : !p.operation ? (
        // A change of a series that wrote nothing.
        <>
          <p>
            {t([`undoAction_${p.action}`, 'undoAction_update'])} : {p.schedule!.payee ?? t('series')},{' '}
            <Money value={p.schedule!.amount.amount} currency={p.schedule!.amount.currency} signed />
          </p>
          {!p.possible && <p className="error">{t([`undo_${p.reason}`, 'error_undo_blocked'])}</p>}
        </>
      ) : (
        <>
          <p>
            {t([`undoAction_${p.action}`, 'undoAction_update'])} : {p.operation.payee ?? (restored ? name(restored) : t('operation'))},{' '}
            <Money value={p.operation.amount.amount} currency={p.operation.amount.currency} signed />, {writtenDate(p.operation.date)},{' '}
            {account(p.operation.account_id)}
          </p>
          {p.schedule && <p className="hint">{t('undoSeries')}</p>}
          {!p.possible ? (
            <p className="error">{t([`undo_${p.reason}`, 'error_undo_blocked'])}</p>
          ) : !p.restores?.length ? (
            <p>{t(pair ? 'undoRemovesPair' : 'undoRemoves')}</p>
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
      <Button variant="link" onPress={close}>
        {t('close')}
      </Button>
    </Dialog>
  )
}
