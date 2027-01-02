// The preview: what the file would do, the doubts first, then the button that writes it.
import { useMutation, useQuery, useQueryClient, type InfiniteData } from '@tanstack/react-query'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate, useNavigate } from 'react-router'
import { AccountMark } from '../accounts/AccountMark'
import { amountError } from '../accounts/fields'
import { api, ApiError } from '../api/client'
import { useBooks } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { parseBalanceInput } from '../lib/amountInput'
import { dateText } from '../lib/dateInput'
import { formatMoney } from '../money/money'
import { chunkSize } from '../operations/OperationList'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { Pending } from '../ui/Pending'
import { useAction } from '../ui/useAction'
import { AccountStep } from './AccountStep'
import { Categories } from './Categories'
import { answered, patched, singleTransfers, toImport, type Choice, type Preview, type PreviewAccount, type Row } from './model'
import { commitImport, previewQuery, useRows } from './queries'
import { Proof } from './Proof'
import { Doubts, Rows, type Books } from './Rows'
import { Suggestions } from './Suggestions'
import { useGone } from '../lib/useGone'

type Choices = components['schemas']['ImportChoices']
type RowsPage = { rows: Row[]; next_cursor?: string }

type Remap = (file: File) => void
type Batch = { all?: (preview: Preview) => void; more: number }

export function Review({ which, file, remap, ...batch }: { which?: string; file?: File; remap: Remap } & Batch) {
  const { t } = useTranslation()
  const { space } = useSession()
  const preview = useQuery(previewQuery(space.id))
  const { books, queries } = useBooks(space.id)
  // Held while it is written: the preview is gone then, and that is no reason to leave.
  const [writing, setWriting] = useState<Preview>()
  const p = writing ?? preview.data
  if (p === null) return <Navigate to="/import" replace />
  if (!p || !books) {
    return (
      <Page title={t('importCheck')} eyebrow={which}>
        <Pending queries={[preview, ...queries]} />
      </Page>
    )
  }
  return <Content key={p.id} preview={p} books={books} which={which} file={file?.name === p.file_name ? file : undefined} hold={setWriting} remap={remap} {...batch} />
}

function Content({ preview, books, which, file, hold, remap, all, more }: { preview: Preview; books: Books; which?: string; file?: File; hold: (p?: Preview) => void; remap: Remap } & Batch) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const navigate = useNavigate()
  const queries = useQueryClient()
  const [changing, setChanging] = useState(false)
  const [changed, setChanged] = useState(false)
  const { busy, error, run } = useAction()
  const gone = useGone()
  const rowsKey = ['import', space.id, 'rows']
  const params = { path: { space: space.id } }

  const renew = (p: Preview) => {
    queries.setQueryData(previewQuery(space.id).queryKey, p)
    void queries.resetQueries({ queryKey: rowsKey })
    setChanged(true)
  }

  // One after the other, so that the digest shown is that of the last answer.
  const choose = useMutation({
    scope: { id: 'import-choices' },
    mutationKey: ['import-choices'],
    mutationFn: async (body: Choices) => {
      try {
        return (await api.PATCH('/spaces/{space}/imports/preview', { params, body })).data!
      } catch (failure) {
        if (failure instanceof ApiError && failure.code === 'preview_changed') renew(failure.current as unknown as Preview)
        // Shown as chosen already: what the server holds is asked for again.
        else void queries.invalidateQueries({ queryKey: ['import', space.id] })
        throw failure
      }
    },
    // The answer holds the rows it changed: they take their place in the lists at hand. A list of one
    // decision is asked again when a row left its own.
    onSuccess: async ({ changed, moved, ...p }, sent) => {
      // A list on its way would arrive without this answer.
      await queries.cancelQueries({ queryKey: rowsKey })
      queries.setQueryData(previewQuery(space.id).queryKey, p)
      if (!changed) return
      const waiting = new Set(
        queries
          .getMutationCache()
          .findAll({ mutationKey: ['import-choices'], status: 'pending' })
          .map((m) => m.state.variables as Choices)
          .filter((body) => body !== sent)
          .flatMap((body) => body.rows?.map((r) => r.position) ?? []),
      )
      patchRows((rows) => patched(rows, changed, waiting))
      // Not waited for: the next answer need not.
      if (moved) void queries.invalidateQueries({ queryKey: rowsKey, predicate: (query) => query.queryKey[4] !== 'all' })
    },
  })

  const patchRows = (change: (rows: Row[]) => Row[]) =>
    queries.setQueriesData<InfiniteData<RowsPage>>({ queryKey: rowsKey }, (data) =>
      data && { ...data, pages: data.pages.map((page) => ({ ...page, rows: change(page.rows) })) },
    )

  const onChoice = (row: Row, choice: Choice) => {
    choose.mutate({ rows: [{ position: row.position, choice }] })
    const show = () =>
      patchRows((rows) =>
        rows.map((r) =>
          r.position === row.position ? { ...r, choice, category_id: choice.category_id !== undefined ? (choice.category_id ?? undefined) : r.category_id } : r,
        ),
      )
    // At once, or a radio springs back. Again once a list on its way is given up, which puts back what it held.
    show()
    void queries.cancelQueries({ queryKey: rowsKey }).then(show)
  }

  const unknown = preview.accounts?.some((a) => !a.account_id)
  if (unknown || changing) {
    return (
      <AccountStep
        key={String(changing)}
        accounts={preview.accounts ?? []}
        named={preview.history}
        changing={!unknown}
        securities={preview.securities}
        which={which}
        file={file}
        onClose={changing ? () => setChanging(false) : undefined}
        choose={async (accounts) => {
          const next = await choose.mutateAsync({ accounts })
          await queries.resetQueries({ queryKey: rowsKey })
          await queries.invalidateQueries({ queryKey: ['accounts'] })
          return next
        }}
      />
    )
  }

  const count = preview.counts ?? {}
  async function commit(compared: boolean) {
    hold(preview)
    setChanged(false)
    let state
    try {
      state = await commitImport(queries, space.id, preview, compared)
    } catch (failure) {
      hold(undefined)
      if (failure instanceof ApiError && failure.code === 'preview_changed') return renew(failure.current as unknown as Preview)
      throw failure
    }
    // Everything but the preview, which is gone.
    await queries.invalidateQueries({ predicate: (query) => query.queryKey[0] !== 'import' })
    // Gone: a later visit must not offer it for a moment.
    queries.setQueryData(previewQuery(space.id).queryKey, null)
    if (!gone.current) navigate('/import/done', { replace: true, state })
  }

  return (
    <Page title={t('importCheck')} eyebrow={which}>
      <Link to="/import" className="back">
        {t('import')}
      </Link>
      {preview.format === 'csv' &&
        (file ? (
          <Button variant="link" onPress={() => remap(file)}>
            {t('importRemap')}
          </Button>
        ) : (
          <p className="hint">
            <Link to="/import">{t('importRemapGone')}</Link>
          </p>
        ))}
      {changed && (
        <p role="alert" className="card notice-changed">
          {t('importChanged')}
        </p>
      )}
      <div className="review">
        <div className="review-side">
          {preview.read_rows !== undefined || preview.unproven || preview.checks ? <Proof preview={preview} books={books} /> : null}
          {preview.accounts?.map((a) => (
            <AccountCard key={`${a.key} ${a.currency}`} account={a} books={books} rows={preview.accounts!.length === 1 ? Object.entries(count).reduce((sum, [k, n]) => (k === 'left_out' ? sum : sum + n), 0) : undefined} onChange={() => setChanging(true)} />
          ))}
          <dl className="tiles">
            {(['new', 'link', 'known'] as const).map((k) => (
              <div key={k} className={k === 'known' ? 'card quiet' : 'card'}>
                <dt>{t(`importCount_${k}`, { count: count[k] ?? 0 })}</dt>
                <dd>{new Intl.NumberFormat(i18n.language).format(count[k] ?? 0)}</dd>
              </div>
            ))}
          </dl>
          {(count.rejected || count.ignored) && (
            <p className="hint">
              {[count.rejected && t('importCount_rejected', { count: count.rejected }), count.ignored && t('importCount_ignored', { count: count.ignored })]
                .filter(Boolean)
                .join(' · ')}
            </p>
          )}
          {!!preview.missing?.length && (
            <p className="card notice-changed">{t('importMissingHint', { amounts: preview.missing.map((m) => formatMoney(m, i18n.language)).join(', ') })}</p>
          )}
          {preview.accounts?.map(
            (a) =>
              a.earlier && (
                <Earlier key={`${a.key} ${a.currency} ${a.earlier.date}`} account={a} choose={(openings) => choose.mutateAsync({ openings }).then(() => queries.resetQueries({ queryKey: rowsKey }))} busy={choose.isPending} />
              ),
          )}
          {!!preview.positions?.length && (
            <section className="card" aria-labelledby="positions-title">
              <h2 id="positions-title">{t('importPositions')}</h2>
              <ul>
                {preview.positions.map((x) => (
                  <li key={`${x.account_key} ${x.currency} ${x.name}`}>
                    {x.name} · {x.currency}
                  </li>
                ))}
              </ul>
            </section>
          )}
          {!!preview.future && <p className="card notice-changed">{t('importFuture', { count: preview.future })}</p>}
          {!!preview.categories?.length && (
            <Categories
              categories={preview.categories}
              books={books}
              choose={async (categories) => {
                await choose.mutateAsync({ categories })
                await queries.resetQueries({ queryKey: rowsKey })
              }}
            />
          )}
          <Suggestions count={preview.suggest ?? 0} books={books} />
          <Check
            all={all && (() => all(preview))}
            more={more}
            preview={preview}
            books={books}
            onChoice={onChoice}
            onChoices={preview.securities ? (rows) => choose.mutate({ rows }) : undefined}
            busy={busy}
            saving={choose.isPending}
            commit={(compared) => void run(() => commit(compared))}
          >
            <ErrorMessage error={choose.error} />
            <ErrorMessage error={error} />
            {busy && (
              <p role="status" className="hint">
                {t('importWriting')}
              </p>
            )}
          </Check>
        </div>
        <Rest preview={preview} books={books} onChoice={onChoice} />
      </div>
    </Page>
  )
}

/** A file that starts before its account: the start moves back when the person says so. */
function Earlier({ account: a, choose, busy }: { account: PreviewAccount; choose: (openings: NonNullable<Choices['openings']>) => Promise<unknown>; busy: boolean }) {
  const { t, i18n } = useTranslation()
  const e = a.earlier!
  const [balance, setBalance] = useState(e.balance.amount)
  const { error, run } = useAction()
  const day = (d: string) => dateText(d, i18n.language, { day: 'numeric', month: 'long', year: 'numeric' })
  const give = (amount: { amount: string; currency: string } | null) => void run(async () => void (await choose([{ key: a.key, currency: a.currency, balance: amount }])))
  return (
    <Card>
      {e.taken ? (
        <>
          <p>{t('importEarlierTaken', { date: day(e.date), amount: formatMoney(e.balance, i18n.language) })}</p>
          <Button variant="link" isPending={busy} onPress={() => give(null)}>
            {t('importEarlierKeep')}
          </Button>
        </>
      ) : (
        <form
          onSubmit={(event) => {
            event.preventDefault()
            const parsed = parseBalanceInput(balance, a.currency)
            if (!('error' in parsed)) give(parsed.amount)
          }}
        >
          <p>{t('importEarlier', { date: day(e.date), opening: day(e.opening_date) })}</p>
          <Field
            label={t('importEarlierBalance', { date: day(e.date) })}
            value={balance}
            onChange={setBalance}
            isRequired
            validate={(text) => {
              const parsed = parseBalanceInput(text, a.currency)
              return 'error' in parsed ? amountError(t, parsed.error, text, a.currency) : true
            }}
            inputProps={{ autoComplete: 'off' }}
          />
          <Button type="submit" isPending={busy}>
            {t('importEarlierMove')}
          </Button>
        </form>
      )}
      <ErrorMessage error={error} />
    </Card>
  )
}

function AccountCard({ account: a, books, rows, onChange }: { account: PreviewAccount; books: Books; rows?: number; onChange: () => void }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const known = books.accounts.get(a.account_id!)
  const format = new Intl.DateTimeFormat(i18n.language, { day: 'numeric', month: 'long', timeZone: 'UTC' })
  const day = (d: string) => new Date(`${d}T00:00:00Z`)
  const period = a.from && a.to ? format.formatRange(day(a.from), day(a.to)) : a.from && dateText(a.from, i18n.language, { day: 'numeric', month: 'long' })
  return (
    <Card className="row import-account">
      {known && <AccountMark account={known} space={space.id} />}
      <div>
        <h2>{known?.name}</h2>
        <p className="hint">{[period, rows !== undefined && t('importRows', { count: rows })].filter(Boolean).join(' · ')}</p>
      </div>
      <Button variant="link" aria-label={t('importChangeAccount', { name: known?.name })} onPress={onChange}>
        {t('importChange')}
      </Button>
    </Card>
  )
}

/** The doubts, and the button that counts what is left of them. */
function Check({
  preview,
  books,
  onChoice,
  onChoices,
  busy,
  saving,
  commit,
  all,
  more,
  children,
}: {
  all?: () => void
  more: number
  preview: Preview
  books: Books
  onChoice: (row: Row, choice: Choice) => void
  /** Many answers at once, offered for the files of securities alone. */
  onChoices?: (rows: NonNullable<Choices['rows']>) => void
  busy: boolean
  saving: boolean
  commit: (compared: boolean) => void
  children: ReactNode
}) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const list = useRows(space.id, preview.id!, 'check')
  const total = preview.counts?.check ?? 0
  const rows = list.data?.pages.flatMap((p) => p.rows) ?? []
  const complete = total === 0 || (!!list.data && !list.hasNextPage)
  // The button counts every doubt: all of them are asked for.
  useEffect(() => {
    if (list.hasNextPage && !list.isFetchingNextPage && !list.error) void list.fetchNextPage()
  })
  const open = rows.filter((r) => !answered(r.choice))
  const left = complete ? open.length : total
  const transfers = onChoices && complete ? singleTransfers(rows) : []
  const taken = new Set(rows.flatMap((r) => [r.choice?.link, r.choice?.transfer]).filter((id): id is string => !!id))
  const button = useRef<HTMLButtonElement>(null)
  // An unproven document is written once the person says they compared it: the server asks for it too.
  const [compared, setCompared] = useState(false)
  const box = useRef<HTMLInputElement>(null)
  const uncompared = !!preview.unproven && !compared

  const focusDoubt = (position: number) => {
    const field = () => document.querySelector<HTMLElement>(`#doubt-${position} input:not(:disabled)`)
    const found = field()
    if (found) return found.focus()
    // Far away, and so not in the page yet.
    const chunk = Math.floor(rows.findIndex((r) => r.position === position) / chunkSize)
    document.querySelector(`.doubts [data-chunk="${chunk}"]`)?.scrollIntoView()
    setTimeout(() => field()?.focus(), 100)
  }
  const started = useRef(false)
  useEffect(() => {
    if (started.current || !complete) return
    started.current = true
    if (open.length) focusDoubt(open[0].position)
  }, [complete])
  const [goTo, setGoTo] = useState<number | 'button'>()
  useEffect(() => {
    if (goTo === undefined || saving) return
    setGoTo(undefined)
    if (goTo === 'button') button.current?.focus()
    else focusDoubt(goTo)
  }, [goTo, saving])

  const n = toImport(preview.counts)
  const number = new Intl.NumberFormat(i18n.language).format(n)
  return (
    <>
      {total > 0 && (
        <section aria-labelledby="doubts-title">
          <h2 id="doubts-title">{t('importToCheck', { count: total })}</h2>
          {transfers.length > 1 && (
            <p className="card notice-changed">
              {t('importTransfers', { count: transfers.length })}{' '}
              <Button variant="link" isPending={saving} onPress={() => onChoices!(transfers)}>
                {t('importAcceptTransfers', { count: transfers.length })}
              </Button>
            </p>
          )}
          {!list.data ? (
            <Pending queries={[{ data: list.data, error: list.error, refetch: list.refetch }]} />
          ) : (
            <Doubts
              rows={rows}
              books={books}
              taken={taken}
              onChoice={(row, choice, byArrow) => {
                onChoice(row, choice)
                // By the arrows one is still choosing: the focus stays.
                if (!byArrow) setGoTo(open.find((r) => r.position !== row.position)?.position ?? 'button')
              }}
            />
          )}
        </section>
      )}
      {children}
      {preview.unproven && (
        <label className="check">
          <input ref={box} type="checkbox" checked={compared} onChange={(event) => setCompared(event.target.checked)} />
          {t('importCompared')}
        </label>
      )}
      <div className="commit">
        {/* Not disabled: pressed while something is left, it goes there. */}
        <button
          ref={button}
          type="button"
          className="button primary"
          aria-disabled={left > 0 || uncompared || saving || busy || !complete}
          onClick={() => {
            if (open.length) focusDoubt(open[0].position)
            else if (uncompared) box.current?.focus()
            else if (!saving && !busy && complete) commit(compared)
          }}
        >
          {left > 0 ? t('importLeft', { count: left }) : t('importCommit', { count: n, formatted: number })}
        </button>
      </div>
      {all && left === 0 && !uncompared && !saving && !busy && complete && <Button onPress={all}>{t('importAll', { count: more })}</Button>}
    </>
  )
}

const shown = ['all', 'new', 'link', 'known', 'ignored', 'rejected', 'doubt'] as const

function Rest({ preview, books, onChoice }: { preview: Preview; books: Books; onChoice: (row: Row, choice: Choice) => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const [kind, setKind] = useState<(typeof shown)[number]>('all')
  const list = useRows(space.id, preview.id!, kind === 'all' ? undefined : kind)
  // The doubts are above.
  const rows = (list.data?.pages.flatMap((p) => p.rows) ?? []).filter((r) => r.decision !== 'check')
  // A page of doubts alone shows nothing to scroll: the next one is asked for.
  useEffect(() => {
    if (rows.length === 0 && list.hasNextPage && !list.isFetchingNextPage && !list.error) void list.fetchNextPage()
  })
  return (
    <section className="review-rows" aria-labelledby="rest-title">
      <div className="section-head">
        <h2 id="rest-title">{t('importRest')}</h2>
        <select aria-label={t('importShow')} value={kind} onChange={(event) => setKind(event.target.value as typeof kind)}>
          {shown.filter((k) => k !== 'doubt' || kind === 'doubt' || preview.edge_day || preview.unlinked || preview.waiting).map((k) => (
            <option key={k} value={k}>
              {t(`importShow_${k}`)}
            </option>
          ))}
        </select>
      </div>
      {(
        [
          ['importEdgeDay', preview.edge_day],
          ['importUnlinked', preview.unlinked],
          ['importWaiting', preview.waiting],
        ] as const
      ).map(
        ([key, count]) =>
          !!count && (
            <p key={key} className="card notice-changed">
              {t(key, { count })}{' '}
              <Button variant="link" onPress={() => setKind('doubt')}>
                {t('importSee')}
              </Button>
            </p>
          ),
      )}
      {!list.data ? (
        <Pending queries={[{ data: list.data, error: list.error, refetch: list.refetch }]} />
      ) : rows.length === 0 && !list.hasNextPage ? (
        <p className="hint">{t('importNoRows')}</p>
      ) : (
        <Rows key={kind} list={list} rows={rows} books={books} onChoice={onChoice} />
      )}
    </section>
  )
}
