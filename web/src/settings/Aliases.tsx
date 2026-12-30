// The names above payees, at the head of Settings > Payees: those of the family, and those that Talent proposes.
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import { categoriesQuery, useRefresh } from '../api/queries'
import { useSession } from '../auth/session'
import { CategorySelect } from '../linking/CategorySelect'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Confirm } from '../ui/Confirm'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { useAction } from '../ui/useAction'
import { begins, startsOf, type Proposal } from './payeeAlias'

export type Draft = { id?: string; name: string; starts: string[]; category_id?: string }

export function AliasForm({ alias, others, payees, onClose }: { alias: Draft; others: string[]; payees: string[]; onClose: () => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const categories = useQuery(categoriesQuery(space.id)).data ?? []
  const [name, setName] = useState(alias.name)
  const [text, setText] = useState(alias.starts.join(', '))
  const [category, setCategory] = useState(alias.category_id ?? '')
  const [deleting, setDeleting] = useState(false)
  const starts = startsOf(text)
  const taken = payees.filter((p) => begins(p, starts, others))
  if (deleting) {
    return (
      <Confirm
        title={t('deleteTitle', { name: alias.name })}
        confirm={t('delete')}
        onClose={() => setDeleting(false)}
        onConfirm={async () => {
          await api.DELETE('/spaces/{space}/payee-aliases/{id}', { params: { path: { space: space.id, id: alias.id! } } })
          onClose()
          await refresh()
        }}
      >
        <p>{t('aliasDeleteText')}</p>
      </Confirm>
    )
  }
  return (
    <Dialog title={alias.id ? alias.name : t('newAlias')} onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          void run(async () => {
            const body = { name, starts, category_id: category || null }
            if (alias.id) await api.PUT('/spaces/{space}/payee-aliases/{id}', { params: { path: { space: space.id, id: alias.id } }, body })
            else await api.POST('/spaces/{space}/payee-aliases', { params: { path: { space: space.id } }, body })
            onClose()
            await refresh()
          })
        }}
      >
        <Field label={t('name')} value={name} onChange={setName} isRequired maxLength={100} autoComplete="off" />
        <Field label={t('aliasStarts')} value={text} onChange={setText} isRequired autoComplete="off" hint={t('aliasStartsHint')} />
        <CategorySelect label={t('aliasCategory')} categories={categories} value={category} onChange={setCategory} />
        {/* A start that is too short takes too much: it is seen before it is saved. */}
        <div role="status">
          <p>{t('aliasTakes', { count: taken.length })}</p>
          {taken.length > 0 && <p className="hint">{[...taken.slice(0, 8), ...(taken.length > 8 ? ['…'] : [])].join(' · ')}</p>}
        </div>
        <p className="hint">{t('aliasShared')}</p>
        <ErrorMessage error={error} />
        <Button variant="primary" type="submit" isPending={busy} isDisabled={!starts.length}>
          {t('save')}
        </Button>
        {alias.id && <Button onPress={() => setDeleting(true)}>{t('delete')}</Button>}
        <Button variant="link" onPress={onClose}>
          {t('cancel')}
        </Button>
      </form>
    </Dialog>
  )
}

export function Proposals({ proposals, onOpen }: { proposals: Proposal[]; onOpen: (draft: Draft) => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  if (!proposals.length) return null
  return (
    <Card>
      <details>
        <summary>{t('aliasProposals', { count: proposals.length })}</summary>
        <p className="hint">{t('aliasProposalsHint')}</p>
        <ErrorMessage error={error} />
        <ul className="list" aria-label={t('aliasProposals', { count: proposals.length })}>
          {proposals.map((p) => (
            <li key={p.start}>
              <strong>{p.name}</strong>
              <p className="hint">{[...p.payees, ...(p.count > p.payees.length ? ['…'] : [])].join(' · ')}</p>
              <div className="page-actions">
              <Button aria-label={`${t('aliasAccept')} : ${p.name}`} onPress={() => onOpen({ name: p.name, starts: [p.start], category_id: p.category_id })}>
                {t('aliasAccept')}
              </Button>
              <Button
                variant="link"
                isDisabled={busy}
                aria-label={`${t('aliasRefuse')} : ${p.name}`}
                onPress={() =>
                  void run(async () => {
                    await api.POST('/spaces/{space}/payee-aliases/refused', { params: { path: { space: space.id } }, body: { start: p.start } })
                    await refresh()
                  })
                }
              >
                {t('aliasRefuse')}
              </Button>
              </div>
            </li>
          ))}
        </ul>
      </details>
    </Card>
  )
}

