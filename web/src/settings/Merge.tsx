// « Fusionner avec… », for a category or a payee: what it touches is said before it is done.
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import { useRefresh } from '../api/queries'
import { useSession } from '../auth/session'
import { useUndo } from '../operations/UndoDialog'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'

type Named = { id: string; name: string }

export function MergeDialog({ kind, from, targets, onClose }: { kind: 'categories' | 'payees'; from: Named; targets: Named[]; onClose: () => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const toast = useToast()
  const undo = useUndo()
  const { busy, error, run } = useAction()
  const [into, setInto] = useState('')
  const path = { space: space.id, id: from.id }
  const preview = useQuery({
    queryKey: ['merge', space.id, from.id, into],
    enabled: !!into,
    gcTime: 0,
    retry: false,
    queryFn: async () =>
      (await api.GET(kind === 'categories' ? '/spaces/{space}/categories/{id}/merge' : '/spaces/{space}/payees/{id}/merge', { params: { path, query: { into } } })).data!,
  })
  const name = targets.find((c) => c.id === into)?.name
  const lines = preview.data?.budget_lines ?? []
  return (
    <Dialog title={t('mergeTitle', { name: from.name })} onClose={onClose}>
      <label className="field">
        <span>{t('mergeInto')}</span>
        <select value={into} onChange={(event) => setInto(event.target.value)}>
          <option value="">{t('mergeChoose')}</option>
          {targets.map((c) => (
            <option key={c.id} value={c.id}>
              {c.name}
            </option>
          ))}
        </select>
      </label>
      <div role="status">
        {into && preview.data && (
          <>
            <p>{t('mergeCount', { count: preview.data.operations })}</p>
            {preview.data.becomes_shared && <p>{t('mergeShared', { from: from.name, into: name })}</p>}
            {lines.map((l) => (
              <p key={`${l.budget} ${l.side}`}>
                {t(l.added ? 'mergeLinesAdded' : 'mergeLinesKept', { budget: l.budget, from: from.name, into: name })}
                {lines.some((o) => o !== l && o.budget === l.budget) && ` (${t(l.side === 'spent' ? 'spent' : 'receivedSide')})`}
              </p>
            ))}
            <p className="hint">{t('mergeText', { from: from.name, into: name })}</p>
          </>
        )}
      </div>
      <ErrorMessage error={preview.error ?? error} />
      <Button
        variant="primary"
        isDisabled={!preview.data}
        isPending={busy}
        onPress={() =>
          void run(async () => {
            await api.POST(kind === 'categories' ? '/spaces/{space}/categories/{id}/merge' : '/spaces/{space}/payees/{id}/merge', { params: { path }, body: { into } })
            onClose()
            toast({ message: t('merged'), action: { label: t('undo'), run: undo } })
            await refresh()
          })
        }
      >
        {t('merge')}
      </Button>
      <Button variant="link" onPress={onClose}>
        {t('cancel')}
      </Button>
    </Dialog>
  )
}
