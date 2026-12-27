import { useTranslation } from 'react-i18next'
import { ApiError } from '../api/client'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { ErrorMessage } from '../ui/ErrorMessage'
import { useAction } from '../ui/useAction'
import { AuthScreen } from './AuthScreen'
import { addPasskey } from './passkey'
import { signOut } from './signOut'

/** After a recovery code, the session can only add a key. */
export function AddPasskey({ codesLeft, onDone }: { codesLeft: number; onDone: () => unknown }) {
  const { t } = useTranslation()
  const { busy, error, run } = useAction()
  // Ten minutes after the code: a limited session cannot verify again.
  const late = error instanceof ApiError && error.code === 'reauth_required'
  return (
    <AuthScreen title={t('addPasskeyTitle')}>
      <Card>
        <p>{t('addPasskeyText')}</p>
        <p>
          <strong>{t('codesLeft', { count: codesLeft })}</strong>
        </p>
        {late ? <p role="alert">{t('addPasskeyLate')}</p> : <ErrorMessage error={error} />}
        <Button
          variant="primary"
          isPending={busy}
          onPress={() =>
            run(async () => {
              await addPasskey()
              await onDone()
            })
          }
        >
          {t('createPasskey')}
        </Button>
        <Button variant="link" onPress={() => run(signOut)}>
          {t('signOut')}
        </Button>
      </Card>
    </AuthScreen>
  )
}
