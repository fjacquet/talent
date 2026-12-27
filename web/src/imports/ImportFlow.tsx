// Bank files, one after the other. The server holds the preview; only the files still to send and the
// columns of an unknown CSV live here, and are lost with a reload.
import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Route, Routes, useLocation, useNavigate } from 'react-router'
import { ApiError } from '../api/client'
import { useSession } from '../auth/session'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Choose } from './Choose'
import { Done } from './Done'
import { MappingStep } from './MappingStep'
import { inOrder, maxBytes, type Mapping, type Preview } from './model'
import { previewQuery } from './queries'
import { Review } from './Review'
import { upload } from './upload'

export type Queue = { files: File[]; index: number }
export type Unknown = { file: File; needs: NonNullable<Preview['needs_mapping']> }
type Sending = { name: string; sent: number; stop: () => void }

export function ImportFlow() {
  const { t } = useTranslation()
  const { space } = useSession()
  const navigate = useNavigate()
  const { pathname } = useLocation()
  const queries = useQueryClient()
  const [queue, setQueue] = useState<Queue>({ files: [], index: 0 })
  const [unknown, setUnknown] = useState<Unknown>()
  const [sending, setSending] = useState<Sending>()
  const [failed, setFailed] = useState<{ name: string; error: unknown }>()
  const current = useRef<AbortController>(undefined)
  // Leaving the import gives up what is on its way.
  useEffect(() => () => current.current?.abort(), [])
  useEffect(() => setFailed(undefined), [pathname])

  async function send(file: File, mapping?: Mapping, remap?: boolean) {
    setFailed(undefined)
    if (file.size > maxBytes) return setFailed({ name: file.name, error: new ApiError(422, 'too_large') })
    const abort = new AbortController()
    current.current = abort
    const stop = () => abort.abort()
    setSending({ name: file.name, sent: 0, stop })
    try {
      const preview = await upload(space.id, file, mapping, abort.signal, (sent) => setSending({ name: file.name, sent, stop }), remap)
      if (preview.needs_mapping) {
        setUnknown({ file, needs: preview.needs_mapping })
      } else {
        setUnknown(undefined)
        queries.removeQueries({ queryKey: ['import', space.id] })
        queries.setQueryData(previewQuery(space.id).queryKey, preview)
      }
      navigate('/import/preview')
    } catch (error) {
      if (!abort.signal.aborted) setFailed({ name: file.name, error })
      // It may have arrived all the same: what waits on the server is asked for again.
      void queries.invalidateQueries({ queryKey: ['import', space.id] })
    } finally {
      if (current.current === abort) setSending(undefined)
    }
  }

  const start = (files: File[]) => {
    if (files.length === 0) return
    const sorted = inOrder(files)
    setQueue({ files: sorted, index: 0 })
    void send(sorted[0])
  }
  const next =
    queue.index + 1 < queue.files.length
      ? () => {
          setQueue({ ...queue, index: queue.index + 1 })
          void send(queue.files[queue.index + 1])
        }
      : undefined
  const which = queue.files.length > 1 ? t('importFileOf', { n: queue.index + 1, count: queue.files.length }) : undefined

  if (sending) {
    const read = sending.sent >= 1
    return (
      <Page title={t('import')} eyebrow={which}>
        <Card className="sending">
          <p role="status">{t(read ? 'importReading' : 'importSending', { file: sending.name })}</p>
          <progress max={1} value={read ? undefined : sending.sent} aria-label={t('importProgress')} />
          <Button onPress={sending.stop}>{t('cancel')}</Button>
        </Card>
      </Page>
    )
  }
  if (failed) {
    return (
      <Page title={t('import')} eyebrow={which}>
        <Card>
          <p>{failed.name}</p>
          <ErrorMessage error={failed.error} />
          {next && (
            <Button variant="primary" onPress={next}>
              {t('importNext', { n: queue.index + 2, count: queue.files.length })}
            </Button>
          )}
          <Button
            onPress={() => {
              setFailed(undefined)
              setUnknown(undefined)
              navigate('/import')
            }}
          >
            {t('importBack')}
          </Button>
        </Card>
      </Page>
    )
  }
  return (
    <Routes>
      <Route index element={<Choose start={start} forget={() => setUnknown(undefined)} />} />
      <Route
        path="preview"
        element={
          unknown ? (
            <MappingStep key={unknown.file.name} unknown={unknown} which={which} send={(mapping) => void send(unknown.file, mapping)} />
          ) : (
            <Review which={which} file={queue.files[queue.index]} remap={(file) => void send(file, undefined, true)} />
          )
        }
      />
      <Route path="done" element={<Done next={next} which={queue} />} />
    </Routes>
  )
}
