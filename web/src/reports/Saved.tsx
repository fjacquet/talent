// The reports one has saved: opened, renamed and deleted here, and the one on screen saved under a name.
import { useQuery } from '@tanstack/react-query'
import { Pencil, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { useAction } from '../ui/useAction'

export type SavedReport = components['schemas']['SavedReport']
export type ReportSettings = components['schemas']['ReportSettings']

export const useSavedReports = () => {
  const { space } = useSession()
  return useQuery({
    queryKey: ['saved-reports', space.id],
    queryFn: async () => (await api.GET('/spaces/{space}/reports/saved', { params: { path: { space: space.id } } })).data!.reports,
  })
}

export function SavedReports({ saved, onOpen }: { saved: ReturnType<typeof useSavedReports>; onOpen: (report: SavedReport) => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const [renamed, setRenamed] = useState<SavedReport>()
  const { error, run } = useAction()
  // Nothing saved, nothing shown.
  if (!saved.data?.length) return null
  const path = (id: string) => ({ params: { path: { space: space.id, id } } })
  return (
    <details className="saved-reports no-print">
      <summary className="button plain">{t('savedReports', { count: saved.data.length })}</summary>
      <ul>
        {saved.data.map((report) => (
          <li key={report.id}>
            <Button
              variant="link"
              className="name"
              onPress={() => {
                onOpen(report)
              }}
            >
              {report.name}
            </Button>
            <Button variant="link" aria-label={t('renameReport', { name: report.name })} onPress={() => setRenamed(report)}>
              <Pencil aria-hidden="true" />
            </Button>
            <Button
              variant="link"
              className="danger"
              aria-label={t('deleteReport', { name: report.name })}
              onPress={() =>
                void run(async () => {
                  await api.DELETE('/spaces/{space}/reports/saved/{id}', path(report.id))
                  await saved.refetch()
                })
              }
            >
              <Trash2 aria-hidden="true" />
            </Button>
          </li>
        ))}
      </ul>
      <ErrorMessage error={error} />
      {renamed && (
        <NameDialog
          title={t('renameReport', { name: renamed.name })}
          name={renamed.name}
          onClose={() => setRenamed(undefined)}
          onSave={async (name) => {
            await api.PATCH('/spaces/{space}/reports/saved/{id}', { ...path(renamed.id), body: { name } })
            await saved.refetch()
            setRenamed(undefined)
          }}
        />
      )}
    </details>
  )
}

export function NameDialog({
  title,
  name: first,
  hint,
  onSave,
  onClose,
}: {
  title: string
  name: string
  hint?: string
  onSave: (name: string) => Promise<unknown>
  onClose: () => void
}) {
  const { t } = useTranslation()
  const [name, setName] = useState(first)
  const { busy, error, run } = useAction()
  return (
    <Dialog title={title} onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          // A one-field form is sent by Enter even while its button waits.
          if (!busy) void run(() => onSave(name))
        }}
      >
        <Field label={t('name')} value={name} onChange={setName} isRequired maxLength={100} hint={hint} />
        <ErrorMessage error={error} />
        <Button type="submit" variant="primary" isPending={busy}>
          {t('save')}
        </Button>
        <Button variant="link" onPress={onClose}>
          {t('cancel')}
        </Button>
      </form>
    </Dialog>
  )
}
