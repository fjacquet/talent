import { Fingerprint, KeyRound } from 'lucide-react'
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

/** `problem` is why one's own profile could not be read, other than not being signed in. */
export function SignIn({ problem, onDone }: { problem?: unknown; onDone: () => unknown }) {
  const { t } = useTranslation()
  const [withCode, setWithCode] = useState(false)
  const [code, setCode] = useState('')
  const { busy, error, run } = useAction()
  return (
    <AuthScreen title={t('title')} welcome>
      {problem ? (
        <Card>
          <ErrorMessage error={problem} />
          <Button onPress={() => void onDone()}>{t('retry')}</Button>
        </Card>
      ) : null}
      {withCode ? (
        <Card>
          <form
            onSubmit={(event) => {
              event.preventDefault()
              void run(async () => {
                await api.POST('/auth/recovery', { body: { code } })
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
    </AuthScreen>
  )
}
