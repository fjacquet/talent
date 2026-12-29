import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useSession } from '../auth/session'
import { useOffline } from '../offline/Offline'
import { projectsQuery } from './queries'

/** The project an operation goes to: those under way in its currency, and the one it is in. Nothing without any. */
export function ProjectChoice({ value, currency, disabled, onChange }: { value: string; currency: string; disabled?: boolean; onChange: (id: string) => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const offline = useOffline()
  const projects = useQuery({ ...projectsQuery(space.id), enabled: !offline })
  const options = projects.data?.filter((p) => p.id === value || (!p.closed && p.amount.currency === currency)) ?? []
  if (!options.length) return null
  return (
    <label className="field">
      <span>{t('project')}</span>
      <select value={value} disabled={disabled} onChange={(event) => onChange(event.target.value)}>
        <option value="">{t('noProject')}</option>
        {options.map((p) => (
          <option key={p.id} value={p.id}>
            {p.name}
          </option>
        ))}
      </select>
    </label>
  )
}

export function ProjectName({ id }: { id: string }) {
  const { space } = useSession()
  const offline = useOffline()
  return <>{useQuery({ ...projectsQuery(space.id), enabled: !offline }).data?.find((p) => p.id === id)?.name ?? '…'}</>
}
