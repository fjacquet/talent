// Somebody changed it meanwhile: both versions field by field, in words, then saved on the newer one.
// Nothing that was typed is lost: closing the question leaves the form as it was.
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError, type Operation } from '../api/client'
import { merge } from '../api/conflict'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { useAction } from '../ui/useAction'

/** What may conflict, `S` being what the server holds and `V` what a person writes. */
export type Target<S, V> = {
  /** In the order shown. `parts` of V are chosen together. */
  groups: { key: string; label: string; parts: (keyof V)[] }[]
  values: (state: S) => V
  /** Two values are the same when the server would store the same thing. */
  canon: (key: string, values: V) => string
  show: (key: string, values: V) => ReactNode
  /** Writes the groups `keys` of `wanted` on the version of `on`. */
  send: (on: S, wanted: V, keys: string[]) => Promise<Operation>
  /** As it is now, after a version conflict. */
  fetch: (failure: ApiError) => Promise<S>
  /** What the person was editing, when there is nothing left to write. */
  own: (state: S) => Operation
  /** Who changed it since `read`, when it was somebody else. */
  who: (read: S, theirs: S) => Promise<string | undefined>
  /** Enters a deleted one again. */
  recreate?: () => Promise<Operation>
  done: (saved: Saved) => void
}

/** `yes`: written now. `same`: what was asked was there already. `none`: nothing of the person's was to write. */
export type Written = 'yes' | 'same' | 'none'
export type Saved = { operation: Operation; written: Written }

type Question<S, V> = { read: S; mine: V; theirs: S; ask: string[]; apply: string[]; who?: string }

export function useConflict<S, V extends object>(target: Target<S, V>) {
  const [question, setQuestion] = useState<Question<S, V> | 'gone' | 'lost'>()

  const canon = (values: V) => Object.fromEntries(target.groups.map(({ key }) => [key, target.canon(key, values)]))
  /** `base`, with the groups `keys` as `mine` has them. */
  const mix = (base: V, mine: V, keys: string[]) => {
    const parts = target.groups.filter((g) => keys.includes(g.key)).flatMap((g) => g.parts)
    return { ...base, ...Object.fromEntries(parts.map((part) => [part, mine[part]])) }
  }
  /** Says a deletion or a right withdrawn; other failures go on. */
  function unreachable(failure: unknown) {
    if (!(failure instanceof ApiError) || (failure.status !== 404 && failure.status !== 410)) return false
    setQuestion(failure.status === 410 ? 'gone' : 'lost')
    return true
  }

  /** `send` writes `mine`, which the person made from `read`. Nothing is returned while a question is open. */
  async function save(read: S, mine: V, send: () => Promise<Operation>): Promise<Saved | undefined> {
    let theirs: S
    try {
      return { operation: await send(), written: 'yes' }
    } catch (failure) {
      if (unreachable(failure)) return
      if (!(failure instanceof ApiError) || failure.code !== 'version_conflict') throw failure
      try {
        theirs = await target.fetch(failure)
      } catch (again) {
        if (unreachable(again)) return
        throw again
      }
    }
    const { ask, apply } = merge(canon(target.values(read)), canon(mine), canon(target.values(theirs)))
    if (!ask.length) return apply.length ? write(theirs, mine, apply) : { operation: target.own(theirs), written: 'same' }
    setQuestion({ read, mine, theirs, ask, apply, who: await target.who(read, theirs).catch(() => undefined) })
  }

  function write(theirs: S, mine: V, keys: string[]): Promise<Saved | undefined> {
    const wanted = mix(target.values(theirs), mine, keys)
    return save(theirs, wanted, () => target.send(theirs, wanted, keys))
  }

  const finish = (saved: Saved | undefined) => {
    if (!saved) return
    setQuestion(undefined)
    target.done(saved)
  }
  const close = () => setQuestion(undefined)

  const dialog =
    question === 'gone' || question === 'lost' ? (
      <Unreachable gone={question === 'gone'} recreate={question === 'gone' ? target.recreate : undefined} onSaved={(operation) => finish({ operation, written: 'yes' })} onClose={close} />
    ) : (
      question && (
        <Choices
          key={JSON.stringify(canon(target.values(question.theirs)))}
          target={target}
          question={question}
          before={canon(target.values(question.read))}
          onClose={close}
          onChoose={async (mine) => {
            const keys = [...question.apply, ...mine]
            finish(keys.length ? await write(question.theirs, question.mine, keys) : { operation: target.own(question.theirs), written: 'none' })
          }}
        />
      )
    )

  return { save, dialog }
}

function Choices<S, V extends object>({
  target,
  question,
  before,
  onChoose,
  onClose,
}: {
  target: Target<S, V>
  question: Question<S, V>
  before: Record<string, string>
  /** With the groups for which the person keeps their own version. */
  onChoose: (mine: string[]) => Promise<void>
  onClose: () => void
}) {
  const { t } = useTranslation()
  const { busy, error, run } = useAction()
  const [picked, setPicked] = useState<Record<string, 'mine' | 'theirs'>>({})
  const { ask, apply, mine, who } = question
  const theirs = target.values(question.theirs)
  const left = ask.filter((key) => !picked[key]).length
  const rest = target.groups.filter(({ key }) => !ask.includes(key) && !apply.includes(key))
  // Empty in both is not worth a line.
  const same = rest.filter(({ key }) => target.canon(key, mine) === target.canon(key, theirs) && target.canon(key, mine).trim())
  const lists = [
    { title: t('sameInBoth'), values: mine, groups: same },
    // Changed by one of the two only: nothing to choose.
    { title: t('keptFromSaved'), values: theirs, groups: rest.filter((g) => target.canon(g.key, mine) !== target.canon(g.key, theirs) && target.canon(g.key, mine) === before[g.key]) },
    { title: t('keptFromYours'), values: mine, groups: target.groups.filter(({ key }) => apply.includes(key)) },
  ]
  return (
    <Dialog title={who ? t('conflictBy', { name: who }) : t('conflict')} onClose={onClose}>
      <p>{t('conflictText')}</p>
      {target.groups
        .filter(({ key }) => ask.includes(key))
        .map(({ key, label }) => (
          <fieldset key={key} className="choice">
            <legend>{label}</legend>
            {(['theirs', 'mine'] as const).map((side) => (
              <label key={side}>
                <input type="radio" name={`conflict-${key}`} checked={picked[key] === side} onChange={() => setPicked({ ...picked, [key]: side })} />
                <span>
                  <small>{side === 'mine' ? t('yourVersion') : who ? t('savedBy', { name: who }) : t('savedVersion')}</small>
                  {target.show(key, side === 'mine' ? mine : theirs)}
                </span>
              </label>
            ))}
          </fieldset>
        ))}
      {lists.map(
        ({ title, values, groups }) =>
          groups.length > 0 && (
            <section key={title}>
              <h3>{title}</h3>
              <dl className="facts">
                {groups.map(({ key, label }) => (
                  <div key={key}>
                    <dt>{label}</dt>
                    <dd>{target.show(key, values)}</dd>
                  </div>
                ))}
              </dl>
            </section>
          ),
      )}
      <p className="hint" role="status">
        {left > 0 && t('choicesLeft', { count: left })}
      </p>
      <ErrorMessage error={error} />
      <Button variant="primary" isPending={busy} isDisabled={left > 0} onPress={() => run(() => onChoose(ask.filter((key) => picked[key] === 'mine')))}>
        {t('saveChoice')}
      </Button>
      <Button variant="link" onPress={onClose}>
        {t('closeKeepTyped')}
      </Button>
    </Dialog>
  )
}

function Unreachable({
  gone,
  recreate,
  onSaved,
  onClose,
}: {
  gone: boolean
  recreate?: () => Promise<Operation>
  onSaved: (saved: Operation) => void
  onClose: () => void
}) {
  const { t } = useTranslation()
  const { busy, error, run } = useAction()
  return (
    <Dialog title={t(gone ? 'deletedMeanwhile' : 'lostMeanwhile')} onClose={onClose}>
      <p>{t('nothingLost')}</p>
      <ErrorMessage error={error} />
      {recreate && (
        <Button variant="primary" isPending={busy} onPress={() => run(async () => onSaved(await recreate()))}>
          {t('saveAsNew')}
        </Button>
      )}
      <Button onPress={onClose}>{t('backToTyped')}</Button>
    </Dialog>
  )
}
