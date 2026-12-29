import { useTranslation } from 'react-i18next'
import { chooseSpace, useSession } from '../auth/session'

/** The family shown, at the top of every screen, once there are several to choose from. */
export function FamilyChoice() {
  const { t } = useTranslation()
  const { me, space } = useSession()
  if (me.spaces.length < 2) return null
  return (
    <select className="family-choice" aria-label={t('familyShown')} value={space.id} onChange={(event) => chooseSpace(event.target.value)}>
      {me.spaces.map((s) => (
        <option key={s.id} value={s.id}>
          {s.name}
        </option>
      ))}
    </select>
  )
}
