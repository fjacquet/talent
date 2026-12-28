// What a text of the bank, or a payee, says of the category: whole names, and words found in them.
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { ChevronLeft, FileUp, Plus } from 'lucide-react'
import { Fragment, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../api/client'
import { categoriesQuery, useRefresh, type Category } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { useOffline } from '../offline/Offline'
import { RuleList } from '../rules/Rules'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { Disc } from '../ui/Disc'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { Pending } from '../ui/Pending'
import { useAction } from '../ui/useAction'
import { readText } from '../imports/upload'

type Label = components['schemas']['KnownLabel']

const uses = ['expense', 'income', 'both'] as const

export function KnownNames() {
  const { t } = useTranslation()
  const { space } = useSession()
  const [search, setSearch] = useState('')
  const categories = useQuery(categoriesQuery(space.id))
  const labels = useQuery({
    queryKey: ['known', space.id, search.trim()],
    queryFn: async () =>
      (await api.GET('/spaces/{space}/known-labels', { params: { path: { space: space.id }, query: { search: search.trim() } } })).data!,
    placeholderData: keepPreviousData,
  })
  const [target, setTarget] = useState<Label | 'new'>()
  const byId = new Map(categories.data?.map((c) => [c.id, c]))
  return (
    <Page title={t('knownNames')}>
      <Link to="/settings/categories" className="back">
        <ChevronLeft aria-hidden="true" />
        {t('categories')}
      </Link>
      <RuleList />
      <h2>{t('knownNamesFamily')}</h2>
      <Import />
      {!categories.data || !labels.data ? (
        <Pending queries={[categories, labels]} />
      ) : (
        <>
          <Button variant="primary" onPress={() => setTarget('new')}>
            <Plus aria-hidden="true" />
            {t('knownNamesAdd')}
          </Button>
          <label className="field">
            <span>{t('knownNamesSearch')}</span>
            <input type="search" value={search} maxLength={100} onChange={(event) => setSearch(event.target.value)} />
          </label>
          <p className="hint" role="status">
            {t(labels.data.count > labels.data.labels.length ? 'knownNamesSome' : 'knownNamesCount', {
              shown: labels.data.labels.length,
              total: labels.data.count,
            })}
          </p>
          {labels.data.labels.length > 0 && (
            <ul className="card list">
              {labels.data.labels.map((l) => {
                const category = byId.get(l.category_id)
                return (
                  <li key={`${l.kind} ${l.sense} ${l.label}`}>
                    <button type="button" className="link-row" onClick={() => setTarget(l)}>
                      <Disc name={category?.name ?? ''} icon={category?.icon} color={category?.color} />
                      <span>
                        {l.label}
                        <span className="hint">
                          {category?.name} · {t(`known_${l.sense}`)}
                        </span>
                      </span>
                    </button>
                  </li>
                )
              })}
            </ul>
          )}
          {target && <Editor label={target === 'new' ? undefined : target} categories={categories.data} onClose={() => setTarget(undefined)} />}
        </>
      )}
    </Page>
  )
}

function Editor({ label, categories, onClose }: { label?: Label; categories: Category[]; onClose: () => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const [text, setText] = useState(label?.label ?? '')
  const [sense, setSense] = useState<Label['sense']>(label?.sense ?? 'expense')
  const [category, setCategory] = useState(label?.category_id ?? '')
  const params = { path: { space: space.id } }
  const key = { kind: sense === 'both' ? ('word' as const) : ('name' as const), sense, label: text }
  const done = async () => {
    await refresh()
    onClose()
  }
  return (
    <Dialog title={label ? label.label : t('knownNamesAdd')} onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          void run(async () => {
            await api.PUT('/spaces/{space}/known-labels', { params, body: { ...key, category_id: category } })
            await done()
          })
        }}
      >
        {/* What it is called is what it is found by: another text is another name. */}
        {!label && (
          <>
            <Field label={t('knownNamesText')} value={text} onChange={setText} isRequired maxLength={200} autoComplete="off" />
            <fieldset>
              <legend>{t('knownNamesUse')}</legend>
              <div className="segments">
                {uses.map((s) => (
                  <label key={s}>
                    <input type="radio" name="use" checked={sense === s} onChange={() => setSense(s)} />
                    <span>{t(`known_${s}`)}</span>
                  </label>
                ))}
              </div>
            </fieldset>
          </>
        )}
        <label className="field">
          <span>{t('category')}</span>
          <select value={category} required onChange={(event) => setCategory(event.target.value)}>
            <option value="">{t('knownNamesPick')}</option>
            {[...categories]
              .sort((a, b) => a.name.localeCompare(b.name))
              .map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
          </select>
        </label>
        <ErrorMessage error={error} />
        <Button variant="primary" type="submit" isPending={busy}>
          {t('save')}
        </Button>
        <Button variant="link" onPress={onClose}>
          {t('cancel')}
        </Button>
        {label && (
          <Button
            variant="link"
            className="danger"
            isDisabled={busy}
            onPress={() =>
              run(async () => {
                await api.DELETE('/spaces/{space}/known-labels', { params, body: key })
                await done()
              })
            }
          >
            {t('delete')}
          </Button>
        )}
      </form>
    </Dialog>
  )
}

/** Takes in the files of camt-csv, told apart by their names. */
function Import() {
  const offline = useOffline()
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const [result, setResult] = useState<components['schemas']['KnownResult']>()
  const [strange, setStrange] = useState<string[]>([])

  async function send(files: File[]) {
    setResult(undefined)
    const kindOf = (file: File) => (['categories', 'creditors', 'debtors', 'sites'] as const).find((kind) => file.name.toLowerCase().includes(kind))
    setStrange(files.filter((file) => !kindOf(file)).map((file) => file.name))
    const known = files.filter(kindOf)
    if (known.length === 0) return
    const body = Object.fromEntries(await Promise.all(known.map(async (file) => [kindOf(file)!, await readText(file)] as const)))
    const { data } = await api.POST('/spaces/{space}/categories/known', { params: { path: { space: space.id } }, body })
    setResult(data)
    await refresh()
  }

  return (
    <section className="card known-names" aria-labelledby="known-names">
      <h2 id="known-names">{t('knownNamesFiles')}</h2>
      <p className="hint">{t('knownNamesHint')}</p>
      <label className="button file">
        <FileUp aria-hidden="true" />
        {t('knownNamesChoose')}
        <input
          type="file"
          multiple
          disabled={busy}
          accept=".yaml,.yml"
          onChange={(event) => {
            const files = [...(event.target.files ?? [])]
            event.target.value = '' // so that the same files can be chosen again
            if (files.length > 0) void run(() => send(files))
          }}
        />
      </label>
      <p>
        {t('knownNamesExport')}{' '}
        {(['categories.yaml', 'creditors.yaml', 'debtors.yaml', 'sites.yaml'] as const).map((file, i) => (
          <Fragment key={file}>
            {i > 0 && ', '}
            <a
              href={`/api/v1/spaces/${space.id}/known-labels/${file}`}
              download={file}
              aria-disabled={offline || undefined}
              onClick={(event) => offline && event.preventDefault()}
            >
              {file}
            </a>
          </Fragment>
        ))}
      </p>
      <div role="status">
        {result && <p>{t('knownNamesDone', { names: result.names, words: result.words, categories: result.categories })}</p>}
        {result && result.sites > 0 && <p>{t('knownNamesSites', { sites: result.sites })}</p>}
        {result && result.unknown.length > 0 && (
          <>
            <p>{t('knownNamesUnknown')}</p>
            <ul>
              {result.unknown.slice(0, 20).map((u) => (
                <li key={u.label}>{t('knownNamesUnknownLine', { label: u.label, category: u.category })}</li>
              ))}
            </ul>
            {result.unknown.length > 20 && <p>{t('knownNamesMore', { more: result.unknown.length - 20 })}</p>}
          </>
        )}
        {strange.length > 0 && <p>{t('knownNamesStrange', { files: strange.join(', ') })}</p>}
      </div>
      <ErrorMessage error={error} />
    </section>
  )
}
