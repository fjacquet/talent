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
import { useCameFrom } from '../ui/BackLink'
import { Card } from '../ui/Card'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Choose } from './Choose'
import { Done } from './Done'
import { MappingStep } from './MappingStep'
import { History } from './History'
import { keptQueue, leaveQueue } from './kept'
import { byPeriod, inOrder, maxBytes, needsLooking, together, type Mapping, type Outcome, type Preview } from './model'
import { commitImport, previewQuery } from './queries'
import { Review } from './Review'
import { upload } from './upload'
import { useGone } from '../lib/useGone'

export type Queue = { files: File[]; index: number }
export type Unknown = { file: File; needs: NonNullable<Preview['needs_mapping']> }
type Sending = { name: string; sent: number; stop: () => void; sorting?: boolean }

export function ImportFlow() {
  const { t } = useTranslation()
  const { space } = useSession()
  const navigate = useNavigate()
  const { pathname } = useLocation()
  const queries = useQueryClient()
  // Kept from the first screen: the next ones are told nothing.
  const came = useCameFrom()
  const [from] = useState(came)
  const [queue, setQueue] = useState<Queue>(() => keptQueue(space.id))
  // Gone to enter a rejected row by hand, and back: the files that follow are still there.
  const held = useRef(queue)
  held.current = queue
  useEffect(() => () => leaveQueue(space.id, held.current), [space.id])
  const [unknown, setUnknown] = useState<Unknown>()
  const [sending, setSending] = useState<Sending>()
  const [failed, setFailed] = useState<{ name: string; error: unknown }>()
  const current = useRef<AbortController>(undefined)
  const gone = useGone()
  // Leaving the import gives up what is on its way.
  useEffect(() => () => current.current?.abort(), [])
  // A batch: what its files did so far, and whether to go on. What was answered for one file is never
  // answered for another here: a file that asks stops the run.
  const tally = useRef<Outcome>(undefined)
  const [auto, setAuto] = useState<number>()
  const stopped = useRef(false)
  // Held until the screen that follows is there: the preview route, gone empty, would send away from it.
  useEffect(() => {
    if (pathname === '/import/done') setAuto(undefined)
  }, [pathname])
  useEffect(() => setFailed(undefined), [pathname])

  async function send(file: File, mapping?: Mapping, remap?: boolean): Promise<Preview | undefined> {
    setFailed(undefined)
    if (file.size > maxBytes) return void setFailed({ name: file.name, error: new ApiError(422, 'too_large') })
    const abort = new AbortController()
    current.current = abort
    const stop = () => abort.abort()
    setSending({ name: file.name, sent: 0, stop })
    try {
      const preview = await upload(space.id, file, mapping, abort.signal, (sent) => setSending({ name: file.name, sent, stop }), { remap })
      if (preview.needs_mapping) {
        setUnknown({ file, needs: preview.needs_mapping })
      } else {
        setUnknown(undefined)
        queries.removeQueries({ queryKey: ['import', space.id] })
        queries.setQueryData(previewQuery(space.id).queryKey, preview)
      }
      if (!gone.current) navigate('/import/preview')
      return preview
    } catch (error) {
      if (!abort.signal.aborted) setFailed({ name: file.name, error })
      // It may have arrived all the same: what waits on the server is asked for again.
      void queries.invalidateQueries({ queryKey: ['import', space.id] })
    } finally {
      if (current.current === abort) setSending(undefined)
    }
  }

  // Several files are read for their period first, and taken oldest first.
  async function start(files: File[]) {
    if (files.length === 0) return
    let sorted = inOrder(files)
    tally.current = undefined
    if (sorted.length > 1) {
      setFailed(undefined)
      const abort = new AbortController()
      current.current = abort
      const stop = () => abort.abort()
      const periods: { file: File; name: string; from?: string }[] = []
      for (const [n, file] of sorted.entries()) {
        setSending({ name: file.name, sent: n / sorted.length, stop, sorting: true })
        let found: Preview | undefined
        try {
          if (file.size <= maxBytes) found = await upload(space.id, file, undefined, abort.signal, () => {}, { peek: true })
        } catch (error) {
          // A busy server or no network says nothing of the period: taken as none, a recent file would be
          // written before the old ones. One that cannot be read says why at its turn.
          if (!abort.signal.aborted && error instanceof ApiError && (error.status === 429 || error.status === 0 || error.status >= 500)) {
            setSending(undefined)
            setQueue({ files: [], index: 0 })
            return setFailed({ name: file.name, error })
          }
        }
        if (abort.signal.aborted) return setSending(undefined)
        periods.push({ file, name: file.name, from: found?.from })
      }
      sorted = byPeriod(periods).map((p) => p.file)
    }
    setQueue({ files: sorted, index: 0 })
    await send(sorted[0])
  }
  // One press: this file, then each next one that needs no look. The first that does stops there.
  async function all(first: Preview) {
    stopped.current = false
    let preview = first
    try {
      for (let index = queue.index; ; ) {
        setAuto(index)
        tally.current = together(tally.current, await commitImport(queries, space.id, preview, preview === first))
        queries.setQueryData(previewQuery(space.id).queryKey, null)
        // Left meanwhile: nothing more is written, and nothing takes the person back.
        if (gone.current) return
        if (index + 1 >= queue.files.length || stopped.current) break
        setQueue({ files: queue.files, index: ++index })
        const read = await send(queue.files[index])
        if (gone.current) return
        if (!read || read.needs_mapping || needsLooking(read)) return setAuto(undefined)
        preview = read
      }
      navigate('/import/done', { replace: true, state: tally.current })
    } catch (error) {
      // The books changed meanwhile: the preview is shown as it is now.
      void queries.invalidateQueries({ queryKey: ['import', space.id] })
      if (!(error instanceof ApiError && error.code === 'preview_changed')) setFailed({ name: preview.file_name!, error })
      setAuto(undefined)
    } finally {
      void queries.invalidateQueries({ predicate: (query) => query.queryKey[0] !== 'import' })
    }
  }
  const next =
    queue.index + 1 < queue.files.length
      ? () => {
          setQueue({ ...queue, index: queue.index + 1 })
          void send(queue.files[queue.index + 1])
        }
      : undefined
  const which = queue.files.length > 1 ? t('importFileOf', { n: queue.index + 1, count: queue.files.length }) : undefined

  if (auto !== undefined && !failed) {
    return (
      <Page title={t('import')} eyebrow={t('importFileOf', { n: auto + 1, count: queue.files.length })}>
        <Card className="sending">
          <p role="status">{t('importWritingFile', { file: queue.files[auto]?.name })}</p>
          <progress max={queue.files.length} value={auto} aria-label={t('importProgress')} />
          <Button onPress={() => (stopped.current = true)}>{t('importStopAfter')}</Button>
        </Card>
      </Page>
    )
  }
  if (sending) {
    const read = !sending.sorting && sending.sent >= 1
    return (
      <Page title={t('import')} eyebrow={which}>
        <Card className="sending">
          <p role="status">{t(sending.sorting ? 'importSorting' : read ? 'importReading' : 'importSending', { file: sending.name })}</p>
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
      <Route index element={<Choose start={(files) => void start(files)} forget={() => setUnknown(undefined)} from={from} />} />
      <Route path="control" element={<History />} />
      <Route
        path="preview"
        element={
          unknown ? (
            <MappingStep key={unknown.file.name} unknown={unknown} which={which} send={(mapping) => void send(unknown.file, mapping)} />
          ) : (
            <Review
              which={which}
              file={queue.files[queue.index]}
              remap={(file) => void send(file, undefined, true)}
              all={next && ((preview) => void all(preview))}
              more={queue.files.length - queue.index}
            />
          )
        }
      />
      <Route path="done" element={<Done next={next} which={queue} from={from} />} />
    </Routes>
  )
}
