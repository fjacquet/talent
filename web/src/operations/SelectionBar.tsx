// Several operations ticked in the list, and what is done with them in one action.
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, type Operation } from '../api/client'
import { categoriesQuery, useRefresh } from '../api/queries'
import { useSession } from '../auth/session'
import { projectsQuery } from '../projects/queries'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { CategoryOptions } from './CategoryOptions'
import { tree } from './CategoryPicker'
import { fits, most } from './filing'
import { useUndo } from './UndoDialog'

type Props = {
  ticked: Operation[]
  /** All that the filters show, however long the list. */
  onAll: () => Promise<unknown>
  onDone: () => void
}

export function SelectionBar({ ticked, onAll, onDone }: Props) {
  const { t } = useTranslation()
  const { space } = useSession()
  const projects = useQuery(projectsQuery(space.id))
  const [asking, setAsking] = useState<'category' | 'project'>()
  const { busy, error, run } = useAction()
  const none = !ticked.length || ticked.length > most
  return (
    <section className="selection-bar" aria-label={t('selectOperations')}>
      <p role="status">{t(ticked.length > most ? 'selectedTooMany' : 'selected', { count: ticked.length, most })}</p>
      <Button isPending={busy} onPress={() => void run(onAll)}>
        {t('selectAll')}
      </Button>
      <Button variant="primary" isDisabled={none} onPress={() => setAsking('category')}>
        {t('category')}
      </Button>
      {projects.data?.some((p) => !p.closed) && (
        <Button variant="primary" isDisabled={none} onPress={() => setAsking('project')}>
          {t('project')}
        </Button>
      )}
      <Button variant="link" onPress={onDone}>
        {t('cancel')}
      </Button>
      <ErrorMessage error={error} />
      {asking && <FileDialog kind={asking} ticked={ticked} onClose={() => setAsking(undefined)} onDone={onDone} />}
    </section>
  )
}

function FileDialog({ kind, ticked, onClose, onDone }: { kind: 'category' | 'project'; ticked: Operation[]; onClose: () => void; onDone: () => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const toast = useToast()
  const undo = useUndo()
  const { busy, error, run } = useAction()
  const categories = useQuery(categoriesQuery(space.id)).data ?? []
  const projects = useQuery(projectsQuery(space.id)).data?.filter((p) => !p.closed) ?? []
  // Undefined: not chosen. An empty one takes it off.
  const [to, setTo] = useState<string>()
  const taken = ticked.filter((o) => fits(o, kind === 'category' ? kind : { currency: projects.find((p) => p.id === to)?.amount.currency }))
  const left = ticked.length - taken.length
  return (
    <Dialog title={t(kind === 'category' ? 'fileCategory' : 'fileProject', { count: ticked.length })} onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          if (busy || to === undefined || !taken.length) return
          void run(async () => {
            const { data } = await api.POST('/spaces/{space}/operations/file', {
              params: { path: { space: space.id } },
              body: { operation_ids: taken.map((o) => o.id), ...(kind === 'category' ? { category_id: to || null } : { project_id: to || null }) },
            })
            const { changed } = data!
            toast({ message: t('filed', { count: changed }), ...(changed && { action: { label: t('undo'), run: undo } }) })
            onDone()
            await refresh()
          })
        }}
      >
        <label className="field">
          <span>{t(kind)}</span>
          <select value={to ?? '-'} onChange={(event) => setTo(event.target.value)} required>
            <option value="-" disabled>
              {t('choose')}
            </option>
            <option value="">{t(kind === 'category' ? 'noCategory' : 'noProject')}</option>
            {kind === 'category' ? (
              <CategoryOptions categories={tree(categories)} />
            ) : (
              projects.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))
            )}
          </select>
        </label>
        {left > 0 && <p className="hint">{t(kind === 'category' ? 'leftSeveral' : 'leftCurrency', { count: left })}</p>}
        <ErrorMessage error={error} />
        <Button variant="primary" type="submit" isPending={busy} isDisabled={to === undefined || !taken.length}>
          {t('save')}
        </Button>
        <Button variant="link" onPress={onClose}>
          {t('cancel')}
        </Button>
      </form>
    </Dialog>
  )
}
