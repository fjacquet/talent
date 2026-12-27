// Takes back a whole import, after saying what goes. A refusal is said in the dialog.
import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError } from '../api/client'
import { useRefresh } from '../api/queries'
import { useSession } from '../auth/session'
import { Confirm } from '../ui/Confirm'
import { useToast } from '../ui/Toast'
import { importsQuery } from './queries'

type Taken = { id: string; file_name: string; added: number; linked: number }

export function UndoImport({ taken, onClose, onDone }: { taken: Taken; onClose: () => void; onDone: () => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const queries = useQueryClient()
  const refresh = useRefresh()
  const toast = useToast()
  const [working, setWorking] = useState(false)

  async function undo() {
    setWorking(true)
    try {
      await api.DELETE('/spaces/{space}/imports/{id}', { params: { path: { space: space.id, id: taken.id } } })
    } catch (failure) {
      // A lost answer says nothing: the list of imports does.
      const lost = failure instanceof ApiError && (failure.code === 'offline' || failure.code === 'bad_answer')
      const list = lost ? await queries.fetchQuery({ ...importsQuery(space.id), staleTime: 0 }).catch(() => undefined) : undefined
      if (!list || list.some((i) => i.id === taken.id)) throw failure
    } finally {
      setWorking(false)
    }
    toast({ message: t('importUndone') })
    await refresh()
    onDone()
  }

  return (
    <Confirm title={t('importUndoTitle')} confirm={t('importUndo')} keep={t('keep')} onClose={onClose} onConfirm={undo}>
      <p>{taken.file_name}</p>
      <p>{t('importUndoRemoves', { count: taken.added })}</p>
      {taken.linked > 0 && <p>{t('importUndoUnlinks', { count: taken.linked })}</p>}
      <p role="status" className="hint">
        {working && t('importUndoing')}
      </p>
    </Confirm>
  )
}
