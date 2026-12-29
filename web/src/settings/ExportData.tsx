// Everything one sees, as a file: the browser takes it to its downloads.
import { ChevronLeft, Download } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router'
import { api } from '../api/client'
import { verifyAgain } from '../auth/passkey'
import { useSession } from '../auth/session'
import { short } from '../i18n'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { ErrorMessage } from '../ui/ErrorMessage'
import { useAction } from '../ui/useAction'

export function ExportData() {
  const { t, i18n } = useTranslation()
  const { space, me } = useSession()
  const [params, setParams] = useSearchParams()
  const refused = params.get('error')
  const [started, setStarted] = useState(false)
  const form = useRef<HTMLFormElement>(null)
  const { busy, error, run } = useAction()
  const language = short(i18n.language)

  return (
    <Page title={t('exportTitle')}>
      <Link to="/settings" className="back">
        <ChevronLeft aria-hidden="true" />
        {t('navSettings')}
      </Link>
      <Card>
        <p>{t('exportWhat')}</p>
        <ul>
          <li>{t('exportJson')}</li>
          <li>{t('exportCsv')}</li>
          <li>{t('exportLogos')}</li>
        </ul>
        <p>{t('exportOnlySeen')}</p>
        <p>
          <strong>{t('exportClear')}</strong>
        </p>
      </Card>
      {/* A form and not a request of the script: the file goes to the disk as it arrives, on a phone too,
          and the page needs no blob address. */}
      <form ref={form} method="post" action={`/api/v1/spaces/${space.id}/export?language=${language}`} />
      {refused && !started && (
        <p role="alert" className="error">
          {t(refused === 'rate_limited' ? 'exportBusy' : refused === 'unavailable' ? 'error_unavailable' : 'error_internal')}
        </p>
      )}
      <ErrorMessage error={error} />
      <Button
        variant="primary"
        isPending={busy}
        onPress={() =>
          run(async () => {
            setStarted(false)
            setParams({}, { replace: true })
            // The people of a demonstration have no key to verify.
            const { data } = await api.GET('/auth/demo')
            if (!data!.people.some((person) => person.id === me.id)) await verifyAgain()
            form.current!.submit()
            setStarted(true)
          })
        }
      >
        <Download aria-hidden="true" />
        {t('exportButton')}
      </Button>
      <p role="status">{started && t('exportStarted')}</p>
    </Page>
  )
}
