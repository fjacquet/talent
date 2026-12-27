// The sites and logos of merchants, looked up in one go. Only the server visits them, and nothing is
// looked up before the button.
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Ban, ChevronLeft, Pencil, Search, Square } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api, ApiError } from '../api/client'
import { useRefresh } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { Pending } from '../ui/Pending'
import { useAction } from '../ui/useAction'

type Proposal = components['schemas']['LogoProposal']

const perPage = 60

export function Logos() {
  const { t } = useTranslation()
  const { space } = useSession()
  const queries = useQueryClient()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const params = { path: { space: space.id } }
  const key = ['logo-search', space.id]
  const search = useQuery({
    queryKey: key,
    queryFn: async () => (await api.GET('/spaces/{space}/logos/search', { params })).data!,
    refetchInterval: (query) => (query.state.data?.state === 'running' ? 1000 : false),
  })
  // What the person ticked or not; else the sure ones are ticked, the guesses not.
  const [ticked, setTicked] = useState<Record<string, boolean>>({})
  const [page, setPage] = useState(0)
  const [editing, setEditing] = useState<Proposal>()
  const [wait, setWait] = useState(false)
  const [done, setDone] = useState<number>()

  const items = search.data?.items ?? []
  const isTicked = (p: Proposal) => ticked[p.id] ?? p.sure
  const chosen = items.filter(isTicked)
  const pages = Math.max(1, Math.ceil(items.length / perPage))
  const at = Math.min(page, pages - 1)
  const running = search.data?.state === 'running'

  const start = () =>
    run(async () => {
      setWait(false)
      setDone(undefined)
      try {
        const { data } = await api.POST('/spaces/{space}/logos/search', { params })
        setTicked({})
        setPage(0)
        queries.setQueryData(key, data)
      } catch (failure) {
        if (!(failure instanceof ApiError) || failure.code !== 'rate_limited') throw failure
        setWait(true)
      }
    })
  const choose = (apply: string[], refuse: string[]) =>
    run(async () => {
      const { data } = await api.POST('/spaces/{space}/logos/search/apply', { params, body: { apply, refuse } })
      if (apply.length > 0) setDone(data!.applied)
      await refresh()
    })

  return (
    <Page title={t('logos')}>
      <Link to="/settings/categories" className="back">
        <ChevronLeft aria-hidden="true" />
        {t('categories')}
      </Link>
      {!search.data ? (
        <Pending queries={[search]} />
      ) : (
        <>
          <section className="card logo-search">
            <p>{t('logosHint')}</p>
            {running ? (
              <>
                <progress value={search.data.done} max={search.data.total} aria-label={t('logosProgressLabel')} />
                <p>{t('logosProgress', { done: search.data.done, total: search.data.total })}</p>
                <Button isDisabled={busy} onPress={() => run(async () => {
                  await api.DELETE('/spaces/{space}/logos/search', { params })
                  await queries.invalidateQueries({ queryKey: key })
                })}>
                  <Square aria-hidden="true" />
                  {t('logosStop')}
                </Button>
              </>
            ) : (
              <Button variant="primary" isPending={busy} onPress={start}>
                <Search aria-hidden="true" />
                {t('logosStart')}
              </Button>
            )}
            <div role="status">
              {wait && <p>{t('logosWait')}</p>}
              {search.data.state === 'done' && <p>{search.data.total === 0 ? t('logosNothing') : t('logosDone', { found: items.length })}</p>}
              {search.data.state === 'stopped' && <p>{t('logosStopped', { found: items.length })}</p>}
              {search.data.skipped > 0 && <p>{t('logosSkipped', { skipped: search.data.skipped })}</p>}
              {done !== undefined && <p>{t('logosApplied', { applied: done })}</p>}
            </div>
            <ErrorMessage error={error} />
          </section>
          {items.length > 0 && (
            <>
              <Button variant="primary" isDisabled={busy || chosen.length === 0} onPress={() => choose(chosen.map((p) => p.id), [])}>
                {t('logosApply', { count: chosen.length })}
              </Button>
              <ul className="logo-grid" aria-label={t('logosProposals')}>
                {items.slice(at * perPage, (at + 1) * perPage).map((p) => (
                  <li key={p.id} className="card">
                    <label>
                      <input type="checkbox" checked={isTicked(p)} onChange={(event) => setTicked({ ...ticked, [p.id]: event.target.checked })} />
                      <span className="disc logo" aria-hidden="true">
                        <img src={`/api/v1/spaces/${space.id}/logos/search/${p.id}/image?site=${p.site}`} alt="" loading="lazy" />
                      </span>
                      <span>
                        {p.name}
                        <span className="hint">{p.site}</span>
                        {!p.sure && <strong className="hint">{t('logosCheck')}</strong>}
                      </span>
                    </label>
                    <div>
                      <Button variant="link" aria-label={t('logosChangeOf', { name: p.name })} onPress={() => setEditing(p)}>
                        <Pencil aria-hidden="true" />
                        {t('logosChange')}
                      </Button>
                      <Button variant="link" aria-label={t('logosRefuseOf', { name: p.name })} isDisabled={busy} onPress={() => choose([], [p.id])}>
                        <Ban aria-hidden="true" />
                        {t('logosRefuse')}
                      </Button>
                    </div>
                  </li>
                ))}
              </ul>
              {pages > 1 && (
                <nav className="pager" aria-label={t('logosPages')}>
                  <Button isDisabled={at === 0} onPress={() => setPage(at - 1)}>
                    {t('logosPrevious')}
                  </Button>
                  <span>{t('logosPage', { page: at + 1, pages })}</span>
                  <Button isDisabled={at === pages - 1} onPress={() => setPage(at + 1)}>
                    {t('logosNext')}
                  </Button>
                </nav>
              )}
            </>
          )}
          {editing && (
            <Address
              proposal={editing}
              onClose={() => setEditing(undefined)}
              onChange={async () => {
                setTicked({ ...ticked, [editing.id]: true })
                await queries.invalidateQueries({ queryKey: key })
                setEditing(undefined)
              }}
            />
          )}
        </>
      )}
    </Page>
  )
}

function Address({ proposal, onClose, onChange }: { proposal: Proposal; onClose: () => void; onChange: () => unknown }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const { busy, error, run } = useAction()
  const [site, setSite] = useState(proposal.site)
  return (
    <Dialog title={proposal.name} onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          void run(async () => {
            await api.PUT('/spaces/{space}/logos/search/{item}', {
              params: { path: { space: space.id, item: proposal.id } },
              body: { site: site.trim() },
            })
            await onChange()
          })
        }}
      >
        <Field
          label={t('logosAddress')}
          hint={t('logoHint')}
          value={site}
          onChange={setSite}
          isRequired
          maxLength={253}
          autoComplete="off"
          inputProps={{ inputMode: 'url', autoCapitalize: 'none', spellCheck: false }}
        />
        <ErrorMessage error={error} />
        <Button variant="primary" type="submit" isPending={busy}>
          {t('logoSearch')}
        </Button>
        <Button variant="link" onPress={onClose}>
          {t('cancel')}
        </Button>
      </form>
    </Dialog>
  )
}
