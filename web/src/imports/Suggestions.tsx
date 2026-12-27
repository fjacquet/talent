// Categories that an AI service proposes for the merchants without one. Only their names and those of the
// categories are sent; an accepted one becomes a known name.
import { useQueryClient } from '@tanstack/react-query'
import { Sparkles } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { ErrorMessage } from '../ui/ErrorMessage'
import { useAction } from '../ui/useAction'
import type { Books } from './Rows'

type Suggestion = components['schemas']['Suggestion']

export function Suggestions({ count, books }: { count: number; books: Books }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const queries = useQueryClient()
  const { busy, error, run } = useAction()
  const [list, setList] = useState<Suggestion[]>()
  const params = { path: { space: space.id } }
  if (!count && !list?.length) return null

  const ask = () => run(async () => setList((await api.POST('/spaces/{space}/imports/preview/suggestions', { params })).data!.suggestions))
  const accept = (chosen: Suggestion[]) =>
    run(async () => {
      try {
        for (const s of chosen) {
          await api.PUT('/spaces/{space}/known-labels', { params, body: { kind: 'name', sense: 'expense', label: s.name, category_id: s.category_id } })
          setList((now) => now?.filter((x) => x.name !== s.name))
        }
      } finally {
        // The preview files the rows by the new names.
        await queries.invalidateQueries({ queryKey: ['import', space.id] })
      }
    })

  return (
    <Card>
      <section aria-labelledby="suggestions-title">
        <h2 id="suggestions-title">{t('suggestions')}</h2>
        {list === undefined ? (
          <>
            <p className="hint">{t('suggestHint', { count })}</p>
            <Button isPending={busy} onPress={() => void ask()}>
              <Sparkles aria-hidden="true" />
              {t('suggestAsk')}
            </Button>
          </>
        ) : list.length === 0 ? (
          <p role="status">{t('suggestNone')}</p>
        ) : (
          <>
            <p className="hint" role="status">
              {t('suggestKept')}
            </p>
            <ul className="list lines">
              {list.map((s) => (
                <li key={s.name}>
                  <span>
                    {s.name}
                    <small className="hint">{t('suggested', { category: books.categories.get(s.category_id)?.name })}</small>
                  </span>
                  <Button variant="link" isDisabled={busy} aria-label={t('suggestAcceptOne', { name: s.name })} onPress={() => void accept([s])}>
                    {t('suggestAccept')}
                  </Button>
                </li>
              ))}
            </ul>
            {list.length > 1 && (
              <Button isPending={busy} onPress={() => void accept(list)}>
                {t('suggestAll', { count: list.length })}
              </Button>
            )}
          </>
        )}
        <ErrorMessage error={error} />
      </section>
    </Card>
  )
}
