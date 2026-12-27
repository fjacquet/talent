// ESP-5: what the people of a deleted family see, and nothing else. Its administrators also read
// how to get it back.
import { useTranslation } from 'react-i18next'
import type { components } from '../api/schema'
import { AuthScreen } from '../auth/AuthScreen'
import { Unsent } from '../offline/Offline'
import { signOut } from '../auth/signOut'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { ErrorMessage } from '../ui/ErrorMessage'
import { useAction } from '../ui/useAction'
import { Restorable } from './Restorable'

type Profile = components['schemas']['Profile']
export type DeletedSpace = Profile['deleted_spaces'][number]

const key = (family: DeletedSpace) => `talent.deleted.${family.id}.${family.deleted_at}`

/** Whether this device has already been told and moved on. */
export function told(family: DeletedSpace): boolean {
  try {
    return localStorage.getItem(key(family)) !== null
  } catch {
    return false
  }
}

/** `onContinue` is for someone who has another family to go to. */
export function Deleted({ me, families, onContinue }: { me: Profile; families: DeletedSpace[]; onContinue?: () => void }) {
  const { t, i18n } = useTranslation()
  const { busy, error, run } = useAction()
  const sentence = (family: DeletedSpace) =>
    t('deletedFamily', {
      name: family.name,
      date: new Intl.DateTimeFormat(i18n.language, { dateStyle: 'long' }).format(new Date(family.deleted_at)),
    })
  return (
    <AuthScreen title={sentence(families[0])}>
      {families.map((family, i) =>
        i === 0 && !family.restorable_until ? null : (
          <Card key={family.id}>
            {i > 0 && <h2>{sentence(family)}</h2>}
            {family.restorable_until && <Restorable id={family.id} until={family.restorable_until} />}
          </Card>
        ),
      )}
      <Unsent me={me} />
      {!onContinue && <p>{t('deleteMeLater')}</p>}
      <ErrorMessage error={error} />
      {onContinue ? (
        <Button
          variant="primary"
          onPress={() => {
            for (const family of families) {
              try {
                localStorage.setItem(key(family), '1')
              } catch {
                // shortcut: with storage blocked it is said again at the next opening.
              }
            }
            onContinue()
          }}
        >
          {t('continue')}
        </Button>
      ) : (
        <Button isPending={busy} onPress={() => run(signOut)}>
          {t('signOut')}
        </Button>
      )}
    </AuthScreen>
  )
}
