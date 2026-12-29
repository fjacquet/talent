import { useQuery } from '@tanstack/react-query'
import { CalendarClock, Eye, Power, Server, type LucideIcon } from 'lucide-react'
import { useRef, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError } from '../api/client'
import type { components } from '../api/schema'
import { short } from '../i18n'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import type { Color } from '../ui/Disc'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { useAction } from '../ui/useAction'
import { AuthScreen } from './AuthScreen'
import { useInviteToken } from './inviteToken'
import { register } from './passkey'
import { RecoveryCodes } from './RecoveryCodes'
import { chooseSpace, meQuery } from './session'
import { SignInButton } from './SignIn'
import { announceSignIn } from './tabs'

type Announcement = components['schemas']['Announcement']

const unusable = (error: unknown) => error instanceof ApiError && error.code === 'invitation_unusable'
/** No clear answer: the server may have done what was asked. */
export const unanswered = (error: unknown) =>
  error instanceof ApiError && (error.status === 0 || error.status >= 500 || error.code === 'bad_answer')
const leave = () => location.assign('/')
export const privacyPage = 'https://fjacquet.github.io/talent/vie-privee/'

export function Invitation() {
  const token = useInviteToken()
  return <Offer key={token} token={token} />
}

function Offer({ token }: { token: string }) {
  const { t, i18n } = useTranslation()
  const [codes, setCodes] = useState<string[]>()
  const [dead, setDead] = useState(!token)
  // How a registration ended whose answer was lost, and whether one was.
  const [lost, setLost] = useState<'ready' | 'unsure'>()
  const unsettled = useRef(false)
  const me = useQuery(meQuery)
  // Once: the link is used up by accepting it, and must not be asked about again.
  const offer = useQuery({
    queryKey: ['invitation', token],
    queryFn: async () => (await api.POST('/invitations/inspect', { body: { token } })).data!,
    enabled: !dead,
    staleTime: Infinity,
    refetchOnWindowFocus: false,
    gcTime: 0,
  })

  if (codes) {
    return (
      <AuthScreen title={t('codesTitle')} step={t('step2')}>
        <RecoveryCodes codes={codes} onDone={leave} />
      </AuthScreen>
    )
  }
  if (lost) {
    return (
      <AuthScreen title={t(lost === 'ready' ? 'readyTitle' : 'unsureTitle')}>
        <Card>
          <p>{t(lost === 'ready' ? 'readyText' : 'unsureText')}</p>
          <Button variant="primary" onPress={leave}>
            {t(lost === 'ready' ? 'openApp' : 'toSignIn')}
          </Button>
        </Card>
      </AuthScreen>
    )
  }
  if (dead || unusable(offer.error)) {
    return (
      <AuthScreen title={t('deadTitle')}>
        <Card>
          <p>{t('deadText')}</p>
          <Button variant="primary" onPress={leave}>
            {t('toSignIn')}
          </Button>
        </Card>
      </AuthScreen>
    )
  }
  if (offer.error) {
    return (
      <AuthScreen title={t('title')}>
        <Card>
          <ErrorMessage error={offer.error} />
          <Button onPress={() => void offer.refetch()}>{t('retry')}</Button>
        </Card>
      </AuthScreen>
    )
  }
  if (!offer.data || me.isPending) return <div className="splash" />

  const { kind, space_name: space } = offer.data
  // ESP-4: someone who has an account joins this family too, with no new key.
  if (me.data && kind === 'member') {
    return (
      <AuthScreen title={t('memberTitle', { space })}>
        <Notice offer={offer.data} />
        <Join token={token} name={me.data.name} dead={() => setDead(true)} />
      </AuthScreen>
    )
  }
  // A signed-in person who accepted would get a second account.
  if (me.data && kind !== 'recovery') {
    return (
      <AuthScreen title={t('signedInTitle')}>
        <Card>
          <p>{t('signedInText', { name: me.data.name })}</p>
          <Button variant="primary" onPress={leave}>
            {t('openApp')}
          </Button>
        </Card>
      </AuthScreen>
    )
  }

  // A person other than the one who was here before means that the registration went through.
  async function findOut(before: string | undefined) {
    try {
      const { data } = await api.GET('/me')
      if (data!.id !== before) {
        announceSignIn()
        return setLost('ready')
      }
    } catch (error) {
      if (!(error instanceof ApiError && error.code === 'unauthenticated')) throw error
    }
    setLost('unsure')
  }

  async function accept(name: string, spaceName: string) {
    const before = me.data?.id
    let finishing = false
    try {
      const begun = await api.POST('/invitations/accept/begin', {
        body: {
          token,
          name,
          ...(kind === 'space' && { space_name: spaceName, timezone: Intl.DateTimeFormat().resolvedOptions().timeZone }),
        },
      })
      const credential = await register(begun.data!.publicKey)
      finishing = true
      const done = await api.POST('/invitations/accept/finish', {
        body: { credential, language: short(i18n.language) },
      })
      announceSignIn()
      setCodes(done.data!.recovery_codes)
    } catch (error) {
      const unclear = finishing && unanswered(error)
      unsettled.current ||= unclear
      // After an unclear answer, a used link is most likely used by oneself.
      if (unclear || (unsettled.current && unusable(error))) {
        // If the profile cannot be read either, say why the first request failed, and allow another try.
        return findOut(before).catch(() => {
          throw error
        })
      }
      if (!unusable(error)) throw error
      setDead(true)
    }
  }

  const title = kind === 'recovery' ? t('recoveryTitle') : kind === 'member' ? t('memberTitle', { space }) : t('spaceTitle')
  return (
    <AuthScreen title={title} step={t('step1')}>
      {kind === 'recovery' ? (
        <Card>
          <p>{t('recoveryText')}</p>
        </Card>
      ) : (
        <Notice offer={offer.data} />
      )}
      <Accept kind={kind} accept={accept} />
      {kind === 'member' && (
        <Card>
          <p>{t('haveAccount')}</p>
          <SignInButton onDone={() => me.refetch()} />
        </Card>
      )}
    </AuthScreen>
  )
}

function Join({ token, name, dead }: { token: string; name: string; dead: () => void }) {
  const { t, i18n } = useTranslation()
  const { busy, error, run } = useAction()
  async function join() {
    try {
      const { data } = await api.POST('/invitations/join', { body: { token, language: short(i18n.language) } })
      chooseSpace(data!.space_id)
    } catch (failure) {
      if (!unusable(failure)) throw failure
      dead()
    }
  }
  return (
    <Card>
      <p>{t('joinText', { name })}</p>
      <ErrorMessage error={error} />
      <Button variant="primary" isPending={busy} onPress={() => run(join)}>
        {t('join')}
      </Button>
      <Button variant="link" onPress={leave}>
        {t('cancel')}
      </Button>
    </Card>
  )
}

/** SEC-8: who hosts, where, who reads and for how long, before anything is created. */
function Notice({ offer: { operator } }: { offer: Announcement }) {
  const { t } = useTranslation()
  const item = (icon: LucideIcon, color: Color, title: string, text: ReactNode) => (
    <div>
      <ItemDisc icon={icon} color={color} />
      <dt>{title}</dt>
      <dd>{text}</dd>
    </div>
  )
  return (
    <>
      <p className="lead">{t('noticeIntro')}</p>
      <Card>
        <dl className="notice">
          {item(Server, 'green', t('noticeWhoHosts'), t('noticeHost', { operator }))}
          {item(Eye, 'red', t('noticeWhoReads'), (
            <>
              {t('noticeMembers')} <strong>{t('noticeOperator', { operator })}</strong>
            </>
          ))}
          {item(CalendarClock, 'indigo', t('noticeHowLong'), t('noticeRetention', { operator }))}
          {item(Power, 'slate', t('noticeIfStops'), t('noticeStops'))}
        </dl>
        {/* A new window: the link of the invitation is kept by this page only. */}
        <a href={privacyPage} target="_blank" rel="noopener">
          {t('privacyLink')}
        </a>
      </Card>
    </>
  )
}

function ItemDisc({ icon: Icon, color }: { icon: LucideIcon; color: Color }) {
  return (
    <span className={`disc disc-${color}`} aria-hidden="true">
      <Icon />
    </span>
  )
}

function Accept({ kind, accept }: { kind: Announcement['kind']; accept: (name: string, space: string) => Promise<void> }) {
  const { t } = useTranslation()
  const [name, setName] = useState('')
  const [space, setSpace] = useState('')
  const { busy, error, run } = useAction()
  const field = error instanceof ApiError ? error.field : undefined
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault()
        void run(() => accept(name, space))
      }}
    >
      {kind !== 'recovery' && (
        <Card>
          <Field
            label={t('firstName')}
            value={name}
            onChange={setName}
            isRequired
            maxLength={100}
            autoComplete="given-name"
            error={field === 'name' ? t('error_invalid_request') : undefined}
          />
          {kind === 'space' && (
            <Field
              label={t('familyName')}
              value={space}
              onChange={setSpace}
              isRequired
              maxLength={100}
              autoComplete="off"
              error={field === 'space_name' ? t('error_invalid_request') : undefined}
            />
          )}
        </Card>
      )}
      <ErrorMessage error={field === 'name' || field === 'space_name' ? null : error} />
      <Button variant="primary" type="submit" isPending={busy}>
        {t('createPasskey')}
      </Button>
      <Button variant="link" onPress={leave}>
        {t('decline')}
      </Button>
    </form>
  )
}
