// The page of an area: what it has left to do, what one does there, its screens. No figure: the screens have them.
import { ChevronRight, Plus } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate, useParams } from 'react-router'
import { TodoSteps } from '../todo/TodoSteps'
import { Card } from '../ui/Card'
import { areas, type Area } from './areas'
import { Page } from './Page'

function Screens({ of }: { of: Pick<Area, 'to' | 'label' | 'screens'> }) {
  const { t } = useTranslation()
  return (
    <Card className="links">
      {of.screens.map(({ to, label }) => (
        <Link key={to} to={to} className="link-row">
          <span>{t(label)}</span>
          <ChevronRight aria-hidden="true" />
        </Link>
      ))}
    </Card>
  )
}

export function AreaPage() {
  const { t } = useTranslation()
  const { id } = useParams()
  const area = areas.find((a) => a.to === `/areas/${id}`)
  if (!area) return <Navigate to="/areas" replace />
  return (
    <Page title={t(area.label)} eyebrow={t('areas')}>
      <TodoSteps only={area.steps} title={t('todo')} />
      {area.actions.length > 0 && (
        <div className="actions">
          {area.actions.map(({ to, label }) => (
            <Link key={to} to={to} className="button plain">
              <Plus aria-hidden="true" />
              {t(label)}
            </Link>
          ))}
        </div>
      )}
      <Screens of={area} />
    </Page>
  )
}

/** Every area with its screens: what the advanced mode of the phone opens on. */
export function AreasPage() {
  const { t } = useTranslation()
  return (
    <Page title={t('areas')}>
      {areas.map((area) => (
        <section key={area.id} aria-labelledby={`area-${area.id}`}>
          <h2 id={`area-${area.id}`}>
            <Link to={area.to} className="area-name">
              <area.icon aria-hidden="true" />
              {t(area.label)}
            </Link>
          </h2>
          <Screens of={area} />
        </section>
      ))}
    </Page>
  )
}
