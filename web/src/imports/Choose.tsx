import { useQuery } from '@tanstack/react-query'
import { FileText, Upload } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router'
import { api } from '../api/client'
import { accountsQuery, useRefresh } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { dateText, today } from '../lib/dateInput'
import { Page } from '../shell/Page'
import { BackLink } from '../ui/BackLink'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Drop } from '../ui/Drop'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Pending } from '../ui/Pending'
import { useAction } from '../ui/useAction'
import { historyQuery, importsQuery, previewQuery } from './queries'
import { UndoImport } from './UndoImport'

export function Choose({ start, forget, from }: { start: (files: File[]) => void; forget: () => void; from?: string }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const preview = useQuery(previewQuery(space.id))
  // The account that the files are wanted for, only said: each file names its own.
  const [params] = useSearchParams()
  const wanted = useQuery(accountsQuery(space.id)).data?.accounts.find((a) => a.id === params.get('account'))
  const past = useQuery(importsQuery(space.id))
  const history = useQuery(historyQuery(space.id))
  const [undoing, setUndoing] = useState<components['schemas']['ImportSummary']>()

  return (
    <Page title={t('import')} eyebrow={wanted?.name}>
      <BackLink from={from} />
      <div className="columns wide">
        <div className="stack">
          {preview.data && (
            <Card className="pending-import">
              <h2>{t('importPending', { file: preview.data.file_name })}</h2>
              <Link to="/import/preview" className="button primary" onClick={forget}>
                {t('importContinue')}
              </Link>
              <Button
                isPending={busy}
                onPress={() =>
                  void run(async () => {
                    await api.DELETE('/spaces/{space}/imports/preview', { params: { path: { space: space.id } } })
                    await refresh()
                  })
                }
              >
                {t('importDrop')}
              </Button>
              <ErrorMessage error={error} />
            </Card>
          )}
          <Drop icon={Upload} title={t('importChoose')} hint={t('importChooseHint')} accept=".xml,.csv,.txt,.pdf,application/pdf,.xlsx,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" multiple onFiles={start} />
          <p className="hint">{t('importFormats')}</p>
        </div>
        <div className="stack">
          <h2>{t('importPast')}</h2>
          {!!history.data?.length && (
            <Link to="/import/control" className="button plain">
              {t('importControl')}
            </Link>
          )}
          {!past.data ? (
            <Pending queries={[past]} />
          ) : past.data.length === 0 ? (
            <p className="hint">{t('importNone')}</p>
          ) : (
            <>
            <p className="hint">{t('importPastHint')}</p>
            <ul className="card list imports">
              {past.data.map((i) => (
                <li key={i.id} className="item">
                  <FileText aria-hidden="true" />
                  <div>
                    <strong>{i.file_name}</strong>
                    <small className="hint">
                      {dateText(today(new Date(i.done_at)), i18n.language, { day: 'numeric', month: 'long', year: 'numeric' })}
                      {' · '}
                      {t('nOperations', { count: i.added + i.linked, formatted: i.added + i.linked })}
                    </small>
                  </div>
                  <Button variant="link" aria-label={t('importUndoOf', { file: i.file_name })} onPress={() => setUndoing(i)}>
                    {t('importRemove')}
                  </Button>
                </li>
              ))}
            </ul>
            </>
          )}
        </div>
      </div>
      {undoing && <UndoImport taken={undoing} onClose={() => setUndoing(undefined)} onDone={() => setUndoing(undefined)} />}
    </Page>
  )
}
