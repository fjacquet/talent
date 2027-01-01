import { Fingerprint, KeyRound } from 'lucide-react'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { useAction } from '../ui/useAction'
import { AuthScreen } from './AuthScreen'
import { signIn } from './passkey'
import { announceSignIn } from './tabs'

export function SignInButton({ onDone }: { onDone: () => unknown }) {
  const { t } = useTranslation()
  const { busy, error, run } = useAction()
  return (
    <>
      <ErrorMessage error={error} />
      <Button
        variant="primary"
        isPending={busy}
        onPress={() =>
          run(async () => {
            await signIn()
            await onDone()
          })
        }
      >
        <Fingerprint aria-hidden="true" />
        {t('signInPasskey')}
      </Button>
    </>
  )
}

/** Where the server offers a demonstration: enter as one of its people, without a key. */
function Demo({ onDone }: { onDone: () => unknown }) {
  const { t } = useTranslation()
  const { busy, error, run } = useAction()
  const people = useQuery({ queryKey: ['demo'], queryFn: async () => (await api.GET('/auth/demo')).data!.people }).data
  if (!people?.length) return null
  return (
    <Card>
      <h2>{t('demoTitle')}</h2>
      <p>{t('demoText')}</p>
      <ErrorMessage error={error} />
      {people.map((person) => (
        <Button
          key={person.id}
          variant="primary"
          isPending={busy}
          onPress={() =>
            run(async () => {
              await api.POST('/auth/demo', { body: { person: person.id } })
              announceSignIn()
              await onDone()
            })
          }
        >
          {t('demoEnter', { name: person.name })}
        </Button>
      ))}
    </Card>
  )
}

export function SignIn({ onDone }: { onDone: () => unknown }) {
  const { t } = useTranslation()
  const [withCode, setWithCode] = useState(false)
  const [code, setCode] = useState('')
  const { busy, error, run } = useAction()
  return (
    <AuthScreen title={t('title')} welcome>
      {withCode ? (
        <Card>
          <form
            onSubmit={(event) => {
              event.preventDefault()
              // Enter sends even while the button waits: a second sending would spend a used code.
              if (busy) return
              void run(async () => {
                await api.POST('/auth/recovery', { body: { code } })
                announceSignIn()
                await onDone()
              })
            }}
          >
            <Field
              label={t('recoveryCode')}
              hint={t('recoveryCodeHint')}
              value={code}
              onChange={setCode}
              isRequired
              autoFocus
              autoComplete="off"
              spellCheck="false"
              inputProps={{ autoCapitalize: 'characters', className: 'code' }}
            />
            <ErrorMessage error={error} />
            <Button variant="primary" type="submit" isPending={busy}>
              {t('enter')}
            </Button>
          </form>
          <Button variant="link" onPress={() => setWithCode(false)}>
            {t('backToPasskey')}
          </Button>
        </Card>
      ) : (
        <Card>
          <SignInButton onDone={onDone} />
          <p className="hint">{t('signInHint')}</p>
          <Button variant="link" onPress={() => setWithCode(true)}>
            <KeyRound aria-hidden="true" />
            {t('useRecoveryCode')}
          </Button>
        </Card>
      )}
      <p className="hint">{t('needInvitation')}</p>
      <Demo onDone={onDone} />
    </AuthScreen>
  )
}
