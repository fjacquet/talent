// The people of the family: who they are, who may invite and remove, and how one leaves.
import { useQuery } from '@tanstack/react-query'
import { ChevronLeft, UserPlus, UserRound } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api, ApiError } from '../api/client'
import { membersQuery, useRefresh } from '../api/queries'
import { useReauth } from '../auth/reauth'
import { useSession } from '../auth/session'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Confirm } from '../ui/Confirm'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Pending } from '../ui/Pending'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'

type Member = { id: string; name: string; role: 'admin' | 'member'; recovered_at?: string }
type Asking = { what: 'remove' | 'leave' | 'promote' | 'demote'; member: Member }

export function Family() {
  const { t } = useTranslation()
  const { me, space } = useSession()
  const query = useQuery(membersQuery(space.id))
  const admin = space.role === 'admin'
  return (
    <Page title={t('family')} eyebrow={space.name}>
      <Link to="/settings" className="back">
        <ChevronLeft aria-hidden="true" />
        {t('navSettings')}
      </Link>
      <h2>{t('members')}</h2>
      {query.data ? <Members members={query.data} admin={admin} self={me.id} space={space.id} /> : <Pending queries={[query]} />}
      {admin && <Invite space={space.id} />}
      {admin && (
        <Link to="/settings/family/delete" className="button link danger">
          {t('deleteFamily')}
        </Link>
      )}
    </Page>
  )
}

function Members({ members, admin, self, space }: { members: Member[]; admin: boolean; self: string; space: string }) {
  const { t, i18n } = useTranslation()
  const reauth = useReauth()
  const refresh = useRefresh()
  const [asking, setAsking] = useState<Asking>()
  const day = (moment: string) => new Intl.DateTimeFormat(i18n.language, { dateStyle: 'long' }).format(new Date(moment))
  const otherAdmin = members.some((m) => m.role === 'admin' && m.id !== self)

  async function act({ what, member }: Asking) {
    const params = { path: { space, user: member.id } }
    if (what === 'promote' || what === 'demote') {
      await reauth(() => api.PATCH('/spaces/{space}/members/{user}', { params, body: { role: what === 'promote' ? 'admin' : 'member' } }))
      setAsking(undefined)
      return refresh()
    }
    try {
      await reauth(() => api.DELETE('/spaces/{space}/members/{user}', { params }))
    } catch (error) {
      // The same refusal, said to the person it is about.
      if (what === 'leave' && error instanceof ApiError && error.code === 'member_holds_accounts') {
        throw new ApiError(error.status, 'own_accounts')
      }
      throw error
    }
    // A new page: nothing of the family stays in memory.
    if (what === 'leave') return location.assign('/')
    setAsking(undefined)
    await refresh()
  }

  return (
    <>
      <ul className="card list" aria-label={t('members')}>
        {members.map((member) => {
          const mine = member.id === self
          return (
            <li key={member.id} className="item member">
              <span className="disc disc-blue" aria-hidden="true">
                <UserRound />
              </span>
              <div>
                <h3>{mine ? t('you', { name: member.name }) : member.name}</h3>
                <p className="hint">{t(`role_${member.role}`)}</p>
                {member.recovered_at && <p className="hint">{t('accessRecovered', { date: day(member.recovered_at) })}</p>}
              </div>
              <div className="member-actions">
                {admin && !mine && member.role === 'member' && (
                  <Button aria-label={`${t('makeAdmin')} : ${member.name}`} onPress={() => setAsking({ what: 'promote', member })}>
                    {t('makeAdmin')}
                  </Button>
                )}
                {admin && !mine && (
                  <Button aria-label={`${t('remove')} : ${member.name}`} onPress={() => setAsking({ what: 'remove', member })}>
                    {t('remove')}
                  </Button>
                )}
                {mine && admin && otherAdmin && <Button onPress={() => setAsking({ what: 'demote', member })}>{t('stopAdmin')}</Button>}
                {mine && <Button onPress={() => setAsking({ what: 'leave', member })}>{t('leaveFamily')}</Button>}
              </div>
            </li>
          )
        })}
      </ul>
      {asking?.what === 'leave' && members.length === 1 ? (
        // Nobody to hand the family to.
        <Dialog title={t('leaveTitle')} onClose={() => setAsking(undefined)}>
          <p>{t('aloneText')}</p>
          <Button variant="primary" onPress={() => setAsking(undefined)}>
            {t('close')}
          </Button>
        </Dialog>
      ) : asking && (
        <Confirm
          title={t(`${asking.what}Title`, { name: asking.member.name })}
          confirm={t(`${asking.what}Confirm`)}
          onClose={() => setAsking(undefined)}
          onConfirm={() => act(asking)}
        >
          <p>{t(`${asking.what}Text`, { name: asking.member.name })}</p>
        </Confirm>
      )}
    </>
  )
}

/** ESP-2: what the person will and will not see, then the link, once. */
function Invite({ space }: { space: string }) {
  const { t, i18n } = useTranslation()
  const reauth = useReauth()
  const refresh = useRefresh()
  const toast = useToast()
  const { busy, error, run } = useAction()
  // Held here only, never in the query cache: leaving the screen loses it.
  const [link, setLink] = useState<{ url: string; expires_at: string }>()
  const params = { path: { space } }
  const pending = useQuery({
    queryKey: ['invitations', space],
    queryFn: async () => (await api.GET('/spaces/{space}/invitations', { params })).data!.invitations,
  })
  const until = (moment: string) =>
    new Intl.DateTimeFormat(i18n.language, { dateStyle: 'long', timeStyle: 'short' }).format(new Date(moment))

  return (
    <>
      <h2>{t('invite')}</h2>
      <Card>
        <p>{t('inviteSees')}</p>
        <p>
          <strong>{t('inviteHidden')}</strong>
        </p>
        {link && (
          <>
            <label className="invite-link">
              <span>{t('inviteLink')}</span>
              <input readOnly value={link.url} onFocus={(event) => event.target.select()} />
            </label>
            <p className="hint">{t('inviteOnce', { date: until(link.expires_at) })}</p>
            <div className="actions">
              <Button
                onPress={() =>
                  navigator.clipboard.writeText(link.url).then(
                    () => toast({ message: t('copied') }),
                    () => toast({ message: t('linkNotCopied') }),
                  )
                }
              >
                {t('copy')}
              </Button>
              {!!navigator.share && (
                // The sheet closed by the person is not a failure.
                <Button onPress={() => void navigator.share({ url: link.url }).catch(() => {})}>{t('shareLink')}</Button>
              )}
            </div>
          </>
        )}
        <ErrorMessage error={error} />
        <Button
          variant={link ? 'plain' : 'primary'}
          isPending={busy}
          onPress={() =>
            run(async () => {
              const { data } = await reauth(() => api.POST('/spaces/{space}/invitations', { params }))
              setLink(data)
              await refresh()
            })
          }
        >
          <UserPlus aria-hidden="true" />
          {t(link ? 'inviteAnother' : 'inviteSomeone')}
        </Button>
      </Card>
      {!pending.data ? (
        <Pending queries={[pending]} />
      ) : (
        pending.data.length > 0 && (
          <>
            <h2>{t('pendingInvitations')}</h2>
            <ul className="card list" aria-label={t('pendingInvitations')}>
              {pending.data.map((invitation) => (
                <li key={invitation.id} className="item">
                  <div>
                    <p>{t('expiresOn', { date: until(invitation.expires_at) })}</p>
                  </div>
                  <Button
                    aria-label={`${t('remove')} : ${t('expiresOn', { date: until(invitation.expires_at) })}`}
                    onPress={() =>
                      run(async () => {
                        await api.DELETE('/spaces/{space}/invitations/{id}', { params: { path: { space, id: invitation.id } } })
                        // The link on screen may be the one withdrawn.
                        setLink(undefined)
                        await refresh()
                      })
                    }
                  >
                    {t('remove')}
                  </Button>
                </li>
              ))}
            </ul>
          </>
        )
      )}
    </>
  )
}
