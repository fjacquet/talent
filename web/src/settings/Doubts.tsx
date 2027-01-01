// What to settle before the known names are right: the names that a later choice contradicts, and those they lack.
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import { learntQuery, useRefresh, type Category } from '../api/queries'
import { useSession } from '../auth/session'
import { most } from '../operations/filing'
import { useUndo } from '../operations/UndoDialog'
import { Button } from '../ui/Button'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Pending } from '../ui/Pending'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { decisions, doubtKey, pastOffered, type Choice, type Doubt } from './knownModel'

/** The set with `key` in it or not. */
const toggled = (set: ReadonlySet<string>, key: string, on: boolean) => new Set(on ? [...set, key] : [...set].filter((k) => k !== key))

export function Doubts({ categories }: { categories: Category[] }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const toast = useToast()
  const undo = useUndo()
  const { busy, error, run } = useAction()
  const learnt = useQuery(learntQuery(space.id))
  const [ticked, setTicked] = useState<ReadonlySet<string>>(new Set())
  const [unticked, setUnticked] = useState<ReadonlySet<string>>(new Set()) // the past operations to leave
  if (!learnt.data) return <Pending queries={[learnt]} />
  const { doubts, missing } = learnt.data
  const chosen = doubts.filter((d) => ticked.has(doubtKey(d)))
  const name = (id: string) => categories.find((c) => c.id === id)?.name ?? '?'
  const params = { path: { space: space.id } }

  const settle = (list: Doubt[], choice: Choice) =>
    run(async () => {
      try {
        const { data } = await api.POST('/spaces/{space}/learnt-names', { params, body: { decisions: decisions(list, choice, unticked) } })
        const { changed } = data!
        toast(changed ? { message: t('filed', { count: changed }), action: { label: t('undo'), run: undo } } : { message: t('doubtSettled', { count: list.length }) })
      } finally {
        // Also after a refusal: what was shown no longer holds.
        await refresh()
      }
    })

  return (
    <>
      {doubts.length > 0 && (
        <section className="card" aria-labelledby="doubts">
          <h2 id="doubts">{t('doubtsTitle')}</h2>
          {doubts.length > 1 && (
            <label className="check">
              <input
                type="checkbox"
                checked={chosen.length === Math.min(doubts.length, most)}
                onChange={(event) => setTicked(new Set(event.target.checked ? doubts.slice(0, most).map(doubtKey) : []))}
              />
              {t('selectAll')}
            </label>
          )}
          {chosen.length > 0 && (
            <>
              <Button isDisabled={busy || chosen.length > most} onPress={() => void settle(chosen, 'all')}>
                {t('doubtsChange', { count: chosen.length })}
              </Button>
              <Button isDisabled={busy || chosen.length > most} onPress={() => void settle(chosen, 'once')}>
                {t('doubtsOnce', { count: chosen.length })}
              </Button>
              <Button isDisabled={busy || chosen.length > most} onPress={() => void settle(chosen, 'back')}>
                {t('doubtsBack', { count: chosen.length })}
              </Button>
              {chosen.length > most && <p className="hint">{t('doubtsAtMost', { most })}</p>}
            </>
          )}
          <ErrorMessage error={error} />
          <ul className="list">
            {doubts.map((d) => {
              const key = doubtKey(d)
              const back = t('doubtBack', { to: name(d.known_category_id) })
              const about = `${d.name}, ${t(`known_${d.sense}`)}`
              return (
                <li key={key}>
                  <label className="check">
                    <input type="checkbox" checked={ticked.has(key)} onChange={(event) => setTicked(toggled(ticked, key, event.target.checked))} />
                    {d.name} · {t(`known_${d.sense}`)}
                  </label>
                  <p>{t('doubtSaid', { from: name(d.known_category_id), to: name(d.chosen_category_id) })}</p>
                  <p className="hint">{t('doubtCount', { count: d.count, total: d.total, to: name(d.chosen_category_id) })}</p>
                  {pastOffered(d) && (
                    <label className="check">
                      <input
                        type="checkbox"
                        aria-label={`${t('doubtPast')} : ${about}`}
                        checked={!unticked.has(key)} onChange={(event) => setUnticked(toggled(unticked, key, !event.target.checked))} />
                      {t('doubtPast')}
                    </label>
                  )}
                  <Button variant="primary" isDisabled={busy} aria-label={`${t('doubtChange')} : ${about}`} onPress={() => void settle([d], 'all')}>
                    {t('doubtChange')}
                  </Button>
                  <Button variant="link" isDisabled={busy} aria-label={`${t('doubtOnce')} : ${about}`} onPress={() => void settle([d], 'once')}>
                    {t('doubtOnce')}
                  </Button>
                  <Button variant="link" isDisabled={busy} aria-label={`${back} : ${about}`} onPress={() => void settle([d], 'back')}>
                    {back}
                  </Button>
                </li>
              )
            })}
          </ul>
        </section>
      )}
      {missing > 0 && (
        <section className="card" aria-label={t('missingNames', { count: missing })}>
          <p>{t('missingNames', { count: missing })}</p>
          <p className="hint">{t('missingHint')}</p>
          <Button
            isPending={busy}
            onPress={() =>
              void run(async () => {
                const { data } = await api.POST('/spaces/{space}/learnt-names/missing', { params })
                toast({ message: t('missingAdded', { count: data!.added }) })
                await refresh()
              })
            }
          >
            {t('missingAll')}
          </Button>
          {!doubts.length && <ErrorMessage error={error} />}
        </section>
      )}
    </>
  )
}
