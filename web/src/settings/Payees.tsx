// Settings > Payees: search, rename, logo, merge. Names that look alike are put together first.
import { useQuery } from '@tanstack/react-query'
import { ChevronLeft, Plus } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../api/client'
import { categoriesQuery, useRefresh, type Category } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { Disc } from '../ui/Disc'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { LogoPicker, logoUrl } from '../ui/LogoPicker'
import { Pending } from '../ui/Pending'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { AliasForm, Proposals, type Draft } from './Aliases'
import { aliasesQuery } from './payeeAlias'
import { MergeDialog } from './Merge'
import { fold } from '../lib/fold'
import { useAliases } from '../theme'

type Payee = components['schemas']['PayeeSummary']

export function Payees() {
  const { t } = useTranslation()
  const { space } = useSession()
  const query = useQuery({
    queryKey: ['payeeList', space.id],
    queryFn: async () => (await api.GET('/spaces/{space}/payees/all', { params: { path: { space: space.id } } })).data!.payees,
  })
  const categories = useQuery(categoriesQuery(space.id))
  const aliases = useQuery(aliasesQuery(space.id))
  const grouped = useAliases()
  const [draft, setDraft] = useState<Draft>()
  const [search, setSearch] = useState('')
  const [open, setOpen] = useState<string>()
  const shown = (query.data ?? []).filter((p) => fold(p.name).includes(fold(search.trim())))
  const groups = new Map<string, Payee[]>()
  // Under an alias, or among the others: never twice.
  const under = Map.groupBy(shown.filter((p) => grouped && p.alias_id), (p) => p.alias_id!)
  const free = shown.filter((p) => !grouped || !p.alias_id)
  const known = (grouped && aliases.data?.aliases) || []
  for (const p of free) if (p.key) groups.set(p.key, [...(groups.get(p.key) ?? []), p])
  const similar = [...groups.values()].filter((g) => g.length > 1)
  const rest = free.filter((p) => (groups.get(p.key)?.length ?? 0) < 2)
  const current = query.data?.find((p) => p.id === open)
  const usual = (p: Payee) => categories.data?.find((c) => c.id === p.category_id)
  const list = (rows: Payee[], label: string) => (
    <ul className="card list fill" aria-label={label} key={rows[0].id}>
      {rows.map((p) => {
        const category = usual(p)
        return (
          <li key={p.id}>
            <button type="button" className="link-row" onClick={() => setOpen(p.id)}>
              <Disc name={p.name} logo={logoUrl(space.id, p.logo)} icon={category?.icon} color={category?.color} />
              <span>
                {p.name}
                <small className="hint">
                  {[t('payeeUses', { count: p.uses }), category?.name, t(p.shared ? 'payeeShared' : 'payeePrivate')].filter(Boolean).join(' · ')}
                </small>
              </span>
            </button>
          </li>
        )
      })}
    </ul>
  )
  return (
    <Page title={t('payees')} actions={grouped ? [{ label: t('newAlias'), icon: Plus, onPress: () => setDraft({ name: '', starts: [] }) }] : undefined}>
      <Link to="/settings" className="back">
        <ChevronLeft aria-hidden="true" />
        {t('navSettings')}
      </Link>
      {!query.data || !categories.data || !aliases.data ? (
        <Pending queries={[query, categories, aliases]} />
      ) : query.data.length === 0 && known.length === 0 ? (
        <p className="card">{t('payeesNone')}</p>
      ) : (
        <>
          <label className="field">
            <span>{t('payeesSearch')}</span>
            <input type="search" value={search} maxLength={100} onChange={(event) => setSearch(event.target.value)} />
          </label>
          {shown.length === 0 && !known.some((a) => fold(a.name).includes(fold(search.trim()))) && <p className="card">{t('noMatch')}</p>}
          {grouped && !search.trim() && <Proposals proposals={aliases.data.proposals} onOpen={setDraft} />}
          {known
            // One without payee in sight is still there to change.
            .filter((a) => under.has(a.id) || fold(a.name).includes(fold(search.trim())))
            .map((a) => (
              <section key={a.id} aria-label={a.name}>
                <div className="page-actions">
                <h2>
                  {a.name} <small className="hint">{t('payeeAlias')}</small>
                </h2>
                <Button aria-label={`${t('edit')} : ${a.name}`} onPress={() => setDraft(a)}>
                  {t('edit')}
                </Button>
                </div>
                {under.has(a.id) && (
                  <details open={!!search.trim() || undefined}>
                    <summary>{t('aliasPayees', { count: under.get(a.id)!.length })}</summary>
                    {list(under.get(a.id)!, a.name)}
                  </details>
                )}
              </section>
            ))}
          {similar.length > 0 && (
            <>
              <h2>{t('payeesSimilar')}</h2>
              {similar.map((g) => list(g, `${t('payeesSimilar')} : ${g[0].name}`))}
            </>
          )}
          {rest.length > 0 && rest.length < shown.length && <h2>{t('payeesAll')}</h2>}
          {rest.length > 0 && list(rest, t('payees'))}
        </>
      )}
      {draft && <AliasForm key={draft.id ?? draft.name} alias={draft} others={aliases.data?.aliases.filter((a) => a.id !== draft.id).flatMap((a) => a.starts) ?? []} payees={query.data?.map((p) => p.name) ?? []} onClose={() => setDraft(undefined)} />}
      {current && <Editor key={current.id} payee={current} all={query.data!} usual={usual(current)} onClose={() => setOpen(undefined)} />}
    </Page>
  )
}

function Editor({ payee, all, usual, onClose }: { payee: Payee; all: Payee[]; usual?: Category; onClose: () => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const toast = useToast()
  const { busy, error, run } = useAction()
  const [name, setName] = useState(payee.name)
  const [merging, setMerging] = useState(false)
  if (merging) {
    return (
      <MergeDialog
        kind="payees"
        from={payee}
        // Those that look alike first; a common one never goes into a private one.
        targets={all
          .filter((p) => p.id !== payee.id && (p.shared || !payee.shared))
          .sort((a, b) => Number(b.key === payee.key) - Number(a.key === payee.key))}
        onClose={onClose}
      />
    )
  }
  return (
    <Dialog title={payee.name} onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          void run(async () => {
            await api.PATCH('/spaces/{space}/payees/{id}', { params: { path: { space: space.id, id: payee.id } }, body: { name } })
            await refresh()
            toast({ message: t('saved') })
            onClose()
          })
        }}
      >
        <Field label={t('name')} value={name} onChange={setName} isRequired maxLength={100} autoComplete="off" />
        <p className="hint">
          {t('category')} : {usual?.name ?? t('noCategory')}
        </p>
        <ErrorMessage error={error} />
        <Button variant="primary" type="submit" isPending={busy}>
          {t('save')}
        </Button>
      </form>
      <LogoPicker of="payees" id={payee.id} name={payee.name} label={t('payeeSite')} logo={payee.logo} onChange={refresh} />
      <Button onPress={() => setMerging(true)}>{t('mergeWith')}</Button>
      <Button variant="link" onPress={onClose}>
        {t('close')}
      </Button>
    </Dialog>
  )
}
