// Several operations ticked in the list, and what is done with them in one action.
import { useQuery, type UseQueryResult } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api, type Operation } from '../api/client'
import { accountsQuery, categoriesQuery, learntQuery, useRefresh, type Category } from '../api/queries'
import { useSession } from '../auth/session'
import { projectsQuery } from '../projects/queries'
import { firstChanges, otherwise, type Forecast } from '../settings/knownModel'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Pending } from '../ui/Pending'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { canEdit } from './actions'
import { CategoryOptions } from './CategoryOptions'
import { tree } from './CategoryPicker'
import { fits, most, movable } from './filing'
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
  const [asking, setAsking] = useState<'category' | 'project' | 'transfer'>()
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
      <Button variant="primary" isDisabled={none} onPress={() => setAsking('transfer')}>
        {t('makeTransfer')}
      </Button>
      <Button variant="link" onPress={onDone}>
        {t('cancel')}
      </Button>
      <ErrorMessage error={error} />
      {asking === 'transfer' && <MoveDialog ticked={ticked} onClose={() => setAsking(undefined)} onDone={onDone} />}
      {asking && asking !== 'transfer' && <FileDialog kind={asking} ticked={ticked} onClose={() => setAsking(undefined)} onDone={onDone} />}
    </section>
  )
}

/** The choice of the known names, among the ids of the categories. */
const byNames = 'known'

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
  const known = to === byNames
  const taken = ticked.filter((o) => fits(o, kind === 'category' ? kind : { currency: projects.find((p) => p.id === to)?.amount.currency }))
  const left = ticked.length - taken.length
  const ids = taken.map((o) => o.id)
  const [refile, setRefile] = useState(false)
  // A reading, though it is posted: nothing is written.
  const preview = useQuery({
    queryKey: ['filing', space.id, ids],
    enabled: known && ids.length > 0,
    gcTime: 0,
    queryFn: async () =>
      (await api.POST('/spaces/{space}/operations/file/preview', { params: { path: { space: space.id } }, body: { operation_ids: ids, known_names: true } })).data!,
  })
  const found = known ? preview.data : undefined
  const elsewhere = found ? otherwise(found.changes) : 0
  const nothing = !taken.length || (known && !found?.unfiled && !(refile && elsewhere))
  return (
    <Dialog title={t(kind === 'category' ? 'fileCategory' : 'fileProject', { count: ticked.length })} onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          if (busy || to === undefined || nothing) return
          void run(async () => {
            const { data } = await api.POST('/spaces/{space}/operations/file', {
              params: { path: { space: space.id } },
              body: { operation_ids: ids, ...(known ? { known_names: true, ...(refile && elsewhere > 0 && { refile }) } : kind === 'category' ? { category_id: to || null } : { project_id: to || null }) },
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
            {kind === 'category' && <option value={byNames}>{t('fileKnown')}</option>}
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
        {known && <p className="hint">{t('fileKnownHint')}</p>}
        {known && ids.length > 0 && <Preview preview={preview} categories={categories} refile={refile} onRefile={setRefile} />}
        {left > 0 && <p className="hint">{t(kind === 'category' ? 'leftSeveral' : 'leftCurrency', { count: left })}</p>}
        <ErrorMessage error={error} />
        <Button variant="primary" type="submit" isPending={busy} isDisabled={to === undefined || nothing}>
          {t('save')}
        </Button>
        <Button variant="link" onPress={onClose}>
          {t('cancel')}
        </Button>
      </form>
    </Dialog>
  )
}

type PreviewProps = {
  preview: UseQueryResult<Forecast>
  categories: Category[]
  refile: boolean
  onRefile: (on: boolean) => void
}

/** What filing by the known names would do, before it is done. */
function Preview({ preview, categories, refile, onRefile }: PreviewProps) {
  const { t } = useTranslation()
  const { space } = useSession()
  const doubts = useQuery(learntQuery(space.id)).data?.doubts.length
  if (!preview.data) return <Pending queries={[preview]} />
  const { unfiled, unknown, changes } = preview.data
  const { first, more } = firstChanges(changes)
  const name = (id: string) => categories.find((c) => c.id === id)?.name ?? '?'
  return (
    <>
      {!!doubts && (
        <p className="hint">
          {t('fileDoubtsFirst')} <Link to="/settings/known-names">{t('fileDoubtsLink')}</Link>
        </p>
      )}
      <p role="status">
        {t('fileWill', { count: unfiled })} {t('fileUnknown', { count: unknown })}
      </p>
      {changes.length > 0 && (
        <>
          <label className="check">
            <input type="checkbox" checked={refile} onChange={(event) => onRefile(event.target.checked)} />
            {t('fileRefile', { count: otherwise(changes) })}
          </label>
          <ul>
            {first.map((c) => (
              <li key={`${c.name} ${c.from_category_id} ${c.to_category_id}`}>
                {t('fileChange', { name: c.name || t('fileNoPayee'), from: name(c.from_category_id), to: name(c.to_category_id), count: c.count })}
              </li>
            ))}
          </ul>
          {more > 0 && <p>{t('knownNamesMore', { more })}</p>}
        </>
      )}
    </>
  )
}

function MoveDialog({ ticked, onClose, onDone }: { ticked: Operation[]; onClose: () => void; onDone: () => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const toast = useToast()
  const undo = useUndo()
  const { busy, error, run } = useAction()
  // A loan has its own way to be paid.
  const accounts = useQuery(accountsQuery(space.id)).data?.accounts.filter((a) => canEdit(a) && a.type !== 'loan' && ticked.some((o) => movable(o, a))) ?? []
  const [id, setId] = useState('')
  const to = accounts.find((a) => a.id === id)
  const taken = to ? ticked.filter((o) => movable(o, to)) : []
  const left = ticked.length - taken.length
  return (
    <Dialog title={t('moveTitle', { count: ticked.length })} onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          if (busy || !to) return
          void run(async () => {
            await api.POST('/spaces/{space}/operations/move', {
              params: { path: { space: space.id } },
              body: { operation_ids: taken.map((o) => o.id), account_id: to.id },
            })
            toast({ message: t('filed', { count: taken.length }), action: { label: t('undo'), run: undo } })
            onDone()
            await refresh()
          })
        }}
      >
        <label className="field">
          <span>{t('moveAccount')}</span>
          <select value={id} onChange={(event) => setId(event.target.value)} required>
            <option value="" disabled>
              {t('choose')}
            </option>
            {accounts.map((a) => (
              <option key={a.id} value={a.id}>
                {a.name}
              </option>
            ))}
          </select>
        </label>
        <p className="hint">{t('moveHint')}</p>
        {to && left > 0 && <p className="hint">{t('leftMove', { count: left })}</p>}
        <ErrorMessage error={error} />
        <Button variant="primary" type="submit" isPending={busy} isDisabled={!to}>
          {t('save')}
        </Button>
        <Button variant="link" onPress={onClose}>
          {t('cancel')}
        </Button>
      </form>
    </Dialog>
  )
}
