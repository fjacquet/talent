// One more family, apart from the others: its maker is alone in it, and nothing passes between the two.
import { ChevronLeft } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate } from 'react-router'
import { api, ApiError } from '../api/client'
import { useReauth } from '../auth/reauth'
import { administers, chooseSpace, useSession } from '../auth/session'
import { short } from '../i18n'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { useAction } from '../ui/useAction'

export function NewFamily() {
  const { t, i18n } = useTranslation()
  const { me } = useSession()
  const reauth = useReauth()
  const [name, setName] = useState('')
  const { busy, error, run } = useAction()
  if (!administers(me)) return <Navigate to="/settings" replace />
  return (
    <Page title={t('newFamily')}>
      <Link to="/settings" className="back">
        <ChevronLeft aria-hidden="true" />
        {t('navSettings')}
      </Link>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          void run(async () => {
            const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone
            const { data } = await reauth(() => api.POST('/spaces', { body: { name, timezone, language: short(i18n.language) } }))
            chooseSpace(data!.space_id)
          })
        }}
      >
        <Card>
          <p>{t('newFamilyText')}</p>
          <Field
            label={t('newFamilyName')}
            value={name}
            onChange={setName}
            isRequired
            maxLength={100}
            autoComplete="off"
            error={error instanceof ApiError && error.field === 'space_name' ? t('error_invalid_request') : undefined}
          />
        </Card>
        <ErrorMessage error={error} />
        <Button variant="primary" type="submit" isPending={busy}>
          {t('newFamilyCreate')}
        </Button>
      </form>
    </Page>
  )
}
