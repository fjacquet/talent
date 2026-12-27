// ESP-5: the export first, then what is lost and for whom, then the name typed again.
import { useQuery } from '@tanstack/react-query'
import { ChevronLeft, Download, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate } from 'react-router'
import { api } from '../api/client'
import { membersQuery } from '../api/queries'
import { useReauth } from '../auth/reauth'
import { useSession } from '../auth/session'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { Pending } from '../ui/Pending'
import { useAction } from '../ui/useAction'
import { Restorable } from './Restorable'

// The 720 hours of the server, from now.
const inThirtyDays = () => new Date(Date.now() + 720 * 3600 * 1000).toISOString()

const same = (a: string, b: string) => a.normalize().trim().replace(/\s+/g, ' ') === b.normalize()

export function DeleteFamily() {
  const { t, i18n } = useTranslation()
  const { me, space } = useSession()
  const reauth = useReauth()
  const members = useQuery(membersQuery(space.id))
  const [typed, setTyped] = useState('')
  const [until] = useState(inThirtyDays)
  const { busy, error, run } = useAction()
  if (space.role !== 'admin') return <Navigate to="/settings/family" replace />
  const others = members.data?.filter((member) => member.id !== me.id).map((member) => member.name)

  return (
    <Page title={t('deleteFamily')} eyebrow={space.name}>
      <Link to="/settings/family" className="back">
        <ChevronLeft aria-hidden="true" />
        {t('family')}
      </Link>
      <Card>
        <p>{t('deleteFamilyExport')}</p>
        <Link to="/settings/export" className="link-row">
          <span className="disc disc-blue" aria-hidden="true">
            <Download />
          </span>
          <span>{t('exportTitle')}</span>
        </Link>
      </Card>
      {!others ? (
        <Pending queries={[members]} />
      ) : (
        <Card>
          <p>
            <strong>{t('deleteFamilyEffect')}</strong>
          </p>
          {others.length > 0 && <p>{t('deleteFamilyOthers', { names: new Intl.ListFormat(i18n.language).format(others) })}</p>}
          <Restorable id={space.id} until={until} />
        </Card>
      )}
      <form
        onSubmit={(event) => {
          event.preventDefault()
          void run(async () => {
            await reauth(() => api.DELETE('/spaces/{space}', { params: { path: { space: space.id } }, body: { name: typed } }))
            // A new page: nothing of the family stays on screen or in memory.
            location.assign('/')
          })
        }}
      >
        <Card>
          <Field label={t('deleteFamilyType', { name: space.name })} value={typed} onChange={setTyped} maxLength={100} autoComplete="off" />
        </Card>
        <ErrorMessage error={error} />
        <Button variant="primary" type="submit" isPending={busy} isDisabled={!others || !same(typed, space.name)}>
          <Trash2 aria-hidden="true" />
          {t('deleteFamily')}
        </Button>
      </form>
    </Page>
  )
}
