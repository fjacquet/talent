// PAR-1: who has which right on an account. For its holders only.
import { useQuery } from '@tanstack/react-query'
import { ChevronLeft, UserRound } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate, useParams } from 'react-router'
import { api } from '../api/client'
import { accountsQuery, membersQuery, useRefresh, type Account } from '../api/queries'
import { useReauth } from '../auth/reauth'
import { useSession } from '../auth/session'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Pending } from '../ui/Pending'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'

const levels = ['none', 'balance', 'read', 'edit', 'holder'] as const
type Level = (typeof levels)[number]
type Person = { id: string; name: string; level: Level }

/** The levels that show the history of the account. */
const reads = (level: Level) => levels.indexOf(level) >= levels.indexOf('read')

export function SharePage() {
  const { t } = useTranslation()
  const { space } = useSession()
  const { id } = useParams()
  const query = useQuery(accountsQuery(space.id))
  if (!query.data) {
    return (
      <Page title={t('sharing')}>
        <Pending queries={[query]} />
      </Page>
    )
  }
  const account = query.data.accounts.find((a) => a.id === id)
  if (!account) return <Navigate to="/accounts" replace />
  if (account.level !== 'holder') return <Navigate to={`/accounts/${account.id}`} replace />
  return <Sharing key={account.id} account={account} />
}

function Sharing({ account }: { account: Account }) {
  const { t } = useTranslation()
  const { me, space } = useSession()
  const members = useQuery(membersQuery(space.id))
  const access = useQuery({
    queryKey: ['access', space.id, account.id],
    queryFn: async () =>
      (await api.GET('/spaces/{space}/accounts/{id}/access', { params: { path: { space: space.id, id: account.id } } })).data!.access,
  })
  const [changing, setChanging] = useState<Person>()
  const people = members.data?.map((m) => ({
    id: m.id,
    name: m.name,
    level: (access.data?.find((r) => r.user_id === m.id)?.level ?? 'none') as Level,
  }))
  const onlyHolder = access.data?.filter((r) => r.level === 'holder').length === 1

  return (
    <Page title={t('sharing')} eyebrow={account.name}>
      <Link to={`/accounts/${account.id}`} className="back">
        <ChevronLeft aria-hidden="true" />
        {account.name}
      </Link>
      {!people || !access.data ? (
        <Pending queries={[members, access]} />
      ) : (
        <>
          {people.length === 1 && (
            <Card>
              <p>{t('nobodyToShare')}</p>
              <Link to="/settings/family">{t('family')}</Link>
            </Card>
          )}
          <h2>{t('members')}</h2>
          <ul className="card list" aria-label={t('members')}>
            {people.map((person) => {
              const mine = person.id === me.id
              const last = mine && person.level === 'holder' && onlyHolder
              return (
                <li key={person.id} className="item member">
                  <span className="disc disc-blue" aria-hidden="true">
                    <UserRound />
                  </span>
                  <div>
                    <h3>{mine ? t('you', { name: person.name }) : person.name}</h3>
                    <p>{t(`level_${person.level}`)}</p>
                    <p className="hint">{t(last ? 'lastHolder' : `level_${person.level}_text`)}</p>
                  </div>
                  {!last && (
                    <Button aria-label={`${t('change')} : ${person.name}`} onPress={() => setChanging(person)}>
                      {t('change')}
                    </Button>
                  )}
                </li>
              )
            })}
          </ul>
        </>
      )}
      {changing && <Change account={account} person={changing} onClose={() => setChanging(undefined)} />}
    </Page>
  )
}

function Change({ account, person, onClose }: { account: Account; person: Person; onClose: () => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const reauth = useReauth()
  const refresh = useRefresh()
  const toast = useToast()
  const { busy, error, run } = useAction()
  const [level, setLevel] = useState(person.level)
  const [warned, setWarned] = useState(false)
  const params = { path: { space: space.id, id: account.id } }
  // Before the first right to read: the whole history goes with it.
  const first = reads(level) && !reads(person.level)
  const preview = useQuery({
    queryKey: ['preview', space.id, account.id],
    queryFn: async () => (await api.GET('/spaces/{space}/accounts/{id}/access/preview', { params })).data!.payees,
    enabled: warned,
    gcTime: 0,
  })

  async function save() {
    await reauth(() =>
      api.PUT('/spaces/{space}/accounts/{id}/access/{user}', { params: { path: { ...params.path, user: person.id } }, body: { level } }),
    )
    onClose()
    toast({ message: t('saved') })
    await refresh()
  }

  if (warned) {
    return (
      <Dialog title={t('historyTitle', { name: person.name })} onClose={onClose}>
        {preview.data === undefined ? (
          <Pending queries={[preview]} />
        ) : (
          <>
            <p>
              <strong>{t('historyText')}</strong>
            </p>
            <p>{t('historyPayees', { count: preview.data })}</p>
            <ErrorMessage error={error} />
            <Button variant="primary" isPending={busy} onPress={() => run(save)}>
              {t('historyConfirm')}
            </Button>
          </>
        )}
        <Button variant="link" onPress={onClose}>
          {t('cancel')}
        </Button>
      </Dialog>
    )
  }
  return (
    <Dialog title={t('rightOf', { name: person.name })} onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          if (first) setWarned(true)
          else if (level === person.level) onClose()
          else void run(save)
        }}
      >
        <fieldset className="levels">
          <legend className="sr-only">{t('rightOf', { name: person.name })}</legend>
          {levels.map((choice) => (
            <label key={choice} className="check">
              <input
                type="radio"
                name="level"
                checked={level === choice}
                onChange={() => setLevel(choice)}
                aria-describedby={`level-${choice}`}
                aria-labelledby={`level-name-${choice}`}
              />
              <span>
                <strong id={`level-name-${choice}`}>{t(`level_${choice}`)}</strong>
                <span className="hint" id={`level-${choice}`}>
                  {t(`level_${choice}_text`)}
                </span>
              </span>
            </label>
          ))}
        </fieldset>
        <ErrorMessage error={error} />
        <Button variant="primary" type="submit" isPending={busy}>
          {t(first ? 'continue' : 'save')}
        </Button>
        <Button variant="link" onPress={onClose}>
          {t('cancel')}
        </Button>
      </form>
    </Dialog>
  )
}
