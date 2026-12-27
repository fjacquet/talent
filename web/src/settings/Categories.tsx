import { useQuery } from '@tanstack/react-query'
import { Check, ChevronLeft, FileUp, Plus } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api, ApiError } from '../api/client'
import { categoriesQuery, useRefresh, type Category } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { Disc, icons, type Color } from '../ui/Disc'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { Pending } from '../ui/Pending'
import { useAction } from '../ui/useAction'

type Icon = components['schemas']['Icon']
type Sense = components['schemas']['Sense']

const senses: Sense[] = ['expense', 'income', 'both']
const colors: Color[] = ['slate', 'green', 'blue', 'amber', 'indigo', 'red', 'purple', 'pink', 'teal', 'orange']

/** What the editor opens on: a category, or a new one, maybe under a mother. */
type Target = { category?: Category; parent?: string }

export function Categories() {
  const { t } = useTranslation()
  const { space } = useSession()
  const query = useQuery(categoriesQuery(space.id))
  const [target, setTarget] = useState<Target>()
  const list = [...(query.data ?? [])].sort((a, b) => a.name.localeCompare(b.name))
  const row = (c: Category) => (
    <button type="button" className="link-row" onClick={() => setTarget({ category: c })}>
      <Disc name={c.name} icon={c.icon} color={c.color} />
      <span>{c.name}</span>
      <span className="hint">{t(`sense_${c.sense}`)}</span>
    </button>
  )
  return (
    <Page title={t('categories')}>
      <Link to="/settings" className="back">
        <ChevronLeft aria-hidden="true" />
        {t('navSettings')}
      </Link>
      {!query.data ? (
        <Pending queries={[query]} />
      ) : (
        <>
          <Button variant="primary" onPress={() => setTarget({})}>
            <Plus aria-hidden="true" />
            {t('newCategory')}
          </Button>
          <KnownNames />
          <ul className="category-tree">
            {list
              .filter((c) => !c.parent_id)
              .map((mother) => (
                <li key={mother.id} className="card list">
                  {row(mother)}
                  <ul>
                    {list
                      .filter((c) => c.parent_id === mother.id)
                      .map((child) => (
                        <li key={child.id}>{row(child)}</li>
                      ))}
                  </ul>
                  <Button variant="link" aria-label={t('addSubcategoryTo', { name: mother.name })} onPress={() => setTarget({ parent: mother.id })}>
                    <Plus aria-hidden="true" />
                    {t('addSubcategory')}
                  </Button>
                </li>
              ))}
          </ul>
          {target && <Editor target={target} list={list} onClose={() => setTarget(undefined)} />}
        </>
      )}
    </Page>
  )
}

type Known = components['schemas']['KnownResult']

/** Takes in the files of camt-csv, told apart by their names. */
function KnownNames() {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const [result, setResult] = useState<Known>()
  const [strange, setStrange] = useState<string[]>([])

  async function send(files: File[]) {
    setResult(undefined)
    const kindOf = (file: File) => (['categories', 'creditors', 'debtors'] as const).find((kind) => file.name.toLowerCase().includes(kind))
    setStrange(files.filter((file) => !kindOf(file)).map((file) => file.name))
    const known = files.filter(kindOf)
    if (known.length === 0) return
    const body = Object.fromEntries(await Promise.all(known.map(async (file) => [kindOf(file)!, await file.text()] as const)))
    const { data } = await api.POST('/spaces/{space}/categories/known', { params: { path: { space: space.id } }, body })
    setResult(data)
    await refresh()
  }

  return (
    <section className="card known-names" aria-labelledby="known-names">
      <h2 id="known-names">{t('knownNames')}</h2>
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
      <div role="status">
        {result && <p>{t('knownNamesDone', { names: result.names, words: result.words, categories: result.categories })}</p>}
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

function Editor({ target: { category, parent: under }, list, onClose }: { target: Target; list: Category[]; onClose: () => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const mothers = list.filter((c) => !c.parent_id && c.id !== category?.id)
  const [name, setName] = useState(category?.name ?? '')
  const [parent, setParent] = useState(category?.parent_id ?? under ?? '')
  const [pickedSense, setSense] = useState(category?.sense)
  const [icon, setIcon] = useState<Icon>(category?.icon ?? 'tag')
  const [pickedColor, setColor] = useState(category?.color)
  const [deleting, setDeleting] = useState(false)
  const [replacement, setReplacement] = useState('')
  const mother = list.find((c) => c.id === parent)
  // Until one chooses, a new subcategory is like its mother.
  const sense = pickedSense ?? mother?.sense ?? 'expense'
  const color = pickedColor ?? mother?.color ?? 'slate'
  const path = { space: space.id }

  async function done() {
    await refresh()
    onClose()
  }

  async function save() {
    const body = { name, sense, icon, color }
    if (!category) {
      await api.POST('/spaces/{space}/categories', { params: { path }, body: { ...body, parent_id: parent || null } })
    } else {
      await api.PATCH('/spaces/{space}/categories/{id}', {
        params: { path: { ...path, id: category.id } },
        body: { ...body, ...(parent !== (category.parent_id ?? '') && { parent_id: parent || null }) },
      })
    }
    await done()
  }

  if (deleting && category) {
    return (
      <Dialog title={t('deleteTitle', { name: category.name })} onClose={onClose}>
        <p>{t('deleteCategoryText')}</p>
        <label className="field">
          <span>{t('replaceWith')}</span>
          <select value={replacement} onChange={(event) => setReplacement(event.target.value)}>
            <option value="">{t('noCategory')}</option>
            {list
              .filter((c) => c.id !== category.id && c.sense === category.sense)
              .map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
          </select>
        </label>
        <ErrorMessage error={error} />
        <Button
          variant="primary"
          isPending={busy}
          onPress={() =>
            run(async () => {
              await api.DELETE('/spaces/{space}/categories/{id}', {
                params: { path: { ...path, id: category.id } },
                body: { replacement: replacement || null },
              })
              await done()
            })
          }
        >
          {t('deleteCategory')}
        </Button>
        <Button variant="link" onPress={onClose}>
          {t('cancel')}
        </Button>
      </Dialog>
    )
  }

  return (
    <Dialog title={category ? category.name : t('newCategory')} onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          void run(save)
        }}
      >
        <Field
          label={t('name')}
          value={name}
          onChange={setName}
          isRequired
          maxLength={100}
          autoComplete="off"
          error={error instanceof ApiError && error.field === 'name' ? t('error_invalid_request') : undefined}
        />
        <label className="field">
          <span>{t('motherCategory')}</span>
          <select value={parent} onChange={(event) => setParent(event.target.value)}>
            <option value="">{t('noMother')}</option>
            {mothers.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </select>
        </label>
        <fieldset>
          <legend>{t('sense')}</legend>
          <div className="segments">
            {senses.map((s) => (
              <label key={s}>
                <input type="radio" name="sense" checked={sense === s} onChange={() => setSense(s)} />
                <span>{t(`sense_${s}`)}</span>
              </label>
            ))}
          </div>
        </fieldset>
        <fieldset>
          <legend>{t('color')}</legend>
          <div className="choices">
            {colors.map((c) => (
              <label key={c}>
                <input type="radio" name="color" aria-label={t(`color_${c}`)} checked={color === c} onChange={() => setColor(c)} />
                <span className={`disc disc-${c}`}>{color === c && <Check aria-hidden="true" />}</span>
              </label>
            ))}
          </div>
        </fieldset>
        <fieldset>
          <legend>{t('icon')}</legend>
          <div className="choices">
            {(Object.keys(icons) as Icon[]).map((i) => {
              const Glyph = icons[i]
              return (
                <label key={i}>
                  <input type="radio" name="icon" aria-label={t(`icon_${i}`)} checked={icon === i} onChange={() => setIcon(i)} />
                  <span className={icon === i ? `disc disc-${color}` : 'disc unpicked'}>
                    <Glyph aria-hidden="true" />
                  </span>
                </label>
              )
            })}
          </div>
        </fieldset>
        <ErrorMessage error={error} />
        <Button variant="primary" type="submit" isPending={busy}>
          {t('save')}
        </Button>
        <Button variant="link" onPress={onClose}>
          {t('cancel')}
        </Button>
        {category && (
          <Button variant="link" className="danger" onPress={() => setDeleting(true)}>
            {t('delete')}
          </Button>
        )}
      </form>
    </Dialog>
  )
}
